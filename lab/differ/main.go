// Command differ sends the same random requests to an app and prints what the client saw, for a diff of two versions.
package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/recover"
)

func app(cfg fiber.Config) *fiber.App {
	cfg.StreamRequestBody = true
	if cfg.BodyLimit == 0 {
		cfg.BodyLimit = 50000
	}
	a := fiber.New(cfg)
	a.Use(recover.New())
	h := map[string]fiber.Handler{
		"unread": func(c fiber.Ctx) error { return c.Status(401).SendString("unread") },
		"part": func(c fiber.Ctx) error {
			n, err := io.CopyN(io.Discard, c.BodyStream(), 5000)
			return c.Status(400).SendString(fmt.Sprint(n, err))
		},
		"all": func(c fiber.Ctx) error {
			n, err := io.Copy(io.Discard, c.BodyStream())
			return c.SendString(fmt.Sprint(n, err))
		},
		"body":  func(c fiber.Ctx) error { return c.SendString(fmt.Sprint(len(c.Body()))) },
		"raw":   func(c fiber.Ctx) error { return c.Send(c.Request().Body()) },
		"reset": func(c fiber.Ctx) error { c.Request().ResetBody(); return c.SendString("reset") },
		"close": func(c fiber.Ctx) error { return errors.Join(c.Request().CloseBodyStream(), c.SendString("closed")) },
		"set":   func(c fiber.Ctx) error { c.Request().SetBodyString("other"); return c.Send(c.Body()) },
		"swap": func(c fiber.Ctx) error {
			c.Request().SetBodyStream(strings.NewReader("other"), 5)
			return c.Send(c.Body())
		},
		"echo": func(c fiber.Ctx) error { return c.SendStream(c.BodyStream()) },
		"head": func(c fiber.Ctx) error { return c.SendStream(struct{ io.Reader }{io.LimitReader(c.BodyStream(), 10)}) },
		"form": func(c fiber.Ctx) error {
			f, err := c.MultipartForm()
			if err != nil {
				return c.Status(400).SendString("no form")
			}
			return c.SendString(fmt.Sprint(len(f.File), len(f.Value)))
		},
		"empty":     func(c fiber.Ctx) error { return c.SendStatus(204) },
		"panic":     func(c fiber.Ctx) error { panic("x") },
		"saysclose": func(c fiber.Ctx) error { c.Set("Connection", "close"); return c.SendString("bye") },
		"drop":      func(c fiber.Ctx) error { return c.Drop() },
		"end":       func(c fiber.Ctx) error { c.Status(403); c.SendString("end"); return c.End() },
		"hijack": func(c fiber.Ctx) error {
			c.RequestCtx().Hijack(func(conn net.Conn) { io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Length: 6\r\n\r\nhijack") })
			return c.SendStatus(200)
		},
	}
	a.Use(func(c fiber.Ctx) error { // the target of CONNECT is no path
		if f := h[c.Get("X-Handler")]; f != nil && c.Method() == fiber.MethodConnect {
			return f(c)
		}
		return c.Next()
	})
	for name, f := range h {
		a.All("/"+name, f)
	}
	return a
}

var names = []string{"unread", "part", "all", "body", "raw", "reset", "close", "set", "swap", "echo", "head", "form", "empty", "panic", "saysclose", "drop", "end", "hijack", "missing"}

func main() {
	n, seed := flag.Int("n", 6000, ""), flag.Uint64("seed", 1, "")
	only, repeat := flag.String("only", "", "cases to repeat"), flag.Int("repeat", 40, "")
	flag.Parse()
	ts := httptest.NewUnstartedServer(nil)
	ts.StartTLS()
	cert := ts.TLS.Certificates[0]
	ts.Close()
	type server struct {
		name, addr string
		tls        bool
	}
	var servers []server
	start := func(name string, cfg fiber.Config, perIP int, secure bool) {
		a := app(cfg)
		a.Server().MaxConnsPerIP = perIP
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			panic(err)
		}
		addr := ln.Addr().String()
		if secure {
			ln = tls.NewListener(ln, &tls.Config{Certificates: []tls.Certificate{cert}})
		}
		go a.Listener(ln, fiber.ListenConfig{DisableStartupMessage: true})
		servers = append(servers, server{name, addr, secure})
	}
	start("default", fiber.Config{}, 0, false)
	start("nokeepalive", fiber.Config{DisableKeepalive: true}, 0, false)
	start("perip", fiber.Config{}, 5000, false)
	start("reduce", fiber.Config{ReduceMemoryUsage: true}, 0, false)
	start("tls", fiber.Config{}, 0, true)
	start("smalllimit", fiber.Config{BodyLimit: 1000}, 0, false)
	start("timeouts", fiber.Config{ReadTimeout: 3 * time.Second, WriteTimeout: 3 * time.Second, IdleTimeout: 3 * time.Second}, 0, false)
	time.Sleep(200 * time.Millisecond)

	ids := []int{}
	for i := range *n {
		ids = append(ids, i)
	}
	if *only != "" {
		ids = ids[:0]
		for _, f := range strings.Split(*only, ",") {
			var id int
			fmt.Sscan(f, &id)
			for range *repeat {
				ids = append(ids, id)
			}
		}
	}
	out := make([]string, len(ids))
	sem := make(chan struct{}, 48)
	var wg sync.WaitGroup
	for at, i := range ids {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			r := rand.New(rand.NewPCG(*seed, uint64(i)))
			s := servers[r.IntN(len(servers))]
			var raw bytes.Buffer
			label, last, big := s.name, false, false
			var methods []string
			want := 1 + r.IntN(3)
			for range want {
				name := names[r.IntN(len(names))]
				method := []string{"POST", "POST", "POST", "PUT", "GET", "DELETE"}[r.IntN(6)]
				size := []int{0, 1, 10, 4999, 5000, 5001, 8191, 8192, 8193, 40000, 50001, 100000, 262144, 262145, 270000, 600000}[r.IntN(16)]
				version := "1.1"
				if r.IntN(8) == 0 {
					version = "1.0"
				}
				conn := []string{"", "", "", "", "Connection: close\r\n", "Connection: keep-alive\r\n"}[r.IntN(6)]
				body := bytes.Repeat([]byte("a"), size)
				kind := ""
				head := fmt.Sprintf("%s /%s HTTP/%s\r\nHost: a.test\r\n%s", method, name, version, conn)
				if r.IntN(12) == 0 {
					method = "CONNECT"
					head = fmt.Sprintf("CONNECT a.test:443 HTTP/%s\r\nHost: a.test:443\r\nX-Handler: %s\r\n%s", version, name, conn)
				}
				if name == "form" && r.IntN(2) == 0 {
					body = []byte("--b\r\nContent-Disposition: form-data; name=\"f\"; filename=\"x\"\r\n\r\n" + string(body) + "\r\n--b--\r\n" + strings.Repeat("e", r.IntN(3)*4000))
					head += "Content-Type: multipart/form-data; boundary=b\r\n"
				}
				if r.IntN(10) == 0 {
					head += "Expect: 100-continue\r\n"
					kind += " expect"
				}
				if version == "1.1" && r.IntN(2) == 0 {
					kind += " chunked"
					head += "Transfer-Encoding: chunked\r\n"
					trailer := ""
					if r.IntN(4) == 0 {
						head += "Trailer: X-T\r\n"
						trailer = "X-T: 1\r\n"
					}
					raw.WriteString(head + "\r\n")
					step := []int{size + 1, 1000, 8192, 65536}[r.IntN(4)]
					for p := body; len(p) > 0; {
						k := min(step, len(p))
						fmt.Fprintf(&raw, "%x\r\n%s\r\n", k, p[:k])
						p = p[k:]
					}
					if r.IntN(25) == 0 {
						raw.WriteString("zz\r\n") // malformed
						kind += " malformed"
						last = true
					} else {
						raw.WriteString("0\r\n" + trailer + "\r\n")
					}
				} else {
					fmt.Fprintf(&raw, "%sContent-Length: %d\r\n\r\n", head, len(body))
					if r.IntN(25) == 0 {
						body = body[:len(body)/2] // the client leaves early
						kind += " cut"
						last = true
					}
					raw.Write(body)
				}
				big = big || len(body) > 262144
				methods = append(methods, method)
				label += fmt.Sprintf(" | %s /%s %s %q%s %d", method, name, version, strings.TrimSpace(conn), kind, len(body))
				if last {
					break
				}
			}
			out[at] = fmt.Sprintf("%05d big=%v %s\n      => %s", i, big, label, talk(s.addr, s.tls, raw.Bytes(), last, methods))
		})
	}
	wg.Wait()
	sort.Strings(out)
	fmt.Println(strings.Join(out, "\n"))
	os.Exit(0)
}

// talk sends raw while it reads all that comes back, and tells what that was and how the connection ended.
// methods are those of the requests in raw: a 2xx answer to CONNECT has no content.
func talk(addr string, secure bool, raw []byte, half bool, methods []string) string {
	conn, err := net.Dial("tcp4", addr)
	if err != nil {
		return "dial"
	}
	defer conn.Close()
	tcp := conn.(*net.TCPConn)
	if secure {
		conn = tls.Client(conn, &tls.Config{InsecureSkipVerify: true})
	}
	conn.SetDeadline(time.Now().Add(12 * time.Second))
	go func() {
		for p := raw; len(p) > 0; {
			k := min(32<<10, len(p))
			if _, err := conn.Write(p[:k]); err != nil {
				return
			}
			p = p[k:]
		}
		if half {
			tcp.CloseWrite()
		}
	}()
	br := bufio.NewReader(conn)
	var got []string
	begin := time.Now()
	for {
		// silent for a while: the connection stays open
		if len(got) > 0 {
			conn.SetReadDeadline(time.Now().Add(700 * time.Millisecond))
		}
		if _, err := br.Peek(1); err != nil {
			state := "reset"
			if errors.Is(err, io.EOF) {
				state = "EOF"
			} else if errors.Is(err, os.ErrDeadlineExceeded) {
				state = "open"
			}
			if time.Since(begin) > 6*time.Second {
				state += " SLOW"
			}
			return strings.Join(append(got, state), ", ")
		}
		resp, err := http.ReadResponse(br, nil)
		if err != nil {
			return strings.Join(append(got, "bad answer"), ", ")
		}
		if resp.StatusCode >= 200 && len(methods) > 0 {
			if methods[0] == "CONNECT" && resp.StatusCode < 300 {
				resp.Body = http.NoBody
			}
			methods = methods[1:]
		}
		b, err := io.ReadAll(resp.Body)
		text := string(b)
		if len(b) > 24 {
			text = fmt.Sprintf("%d bytes %x", len(b), sha256.Sum256(b))[:30]
		}
		if err != nil {
			text = "cut body"
		}
		got = append(got, fmt.Sprintf("%d %q close=%v", resp.StatusCode, text, resp.Close))
	}
}
