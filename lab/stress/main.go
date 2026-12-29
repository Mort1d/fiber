// Command stress answers uploads early, to clients that behave in different ways, and shuts the app down at a random
// moment. A client that sends all of its upload checks the answer, and sends the next one on the same connection.
package main

import (
	"bufio"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/recover"
	"github.com/gofiber/fiber/v3/middleware/timeout"
)

var paths = []string{"/unread", "/part", "/all", "/echo", "/panic", "/body", "/timeout"}

func main() {
	var rounds, answers, kept, lost int64
	var worst time.Duration
	for end := time.Now().Add(45 * time.Second); time.Now().Before(end); rounds++ {
		app := fiber.New(fiber.Config{StreamRequestBody: true, BodyLimit: []int{200 << 10, 1000}[rand.IntN(2)]})
		app.Use(func(c fiber.Ctx) error { c.Set("X-Id", c.Get("X-Id")); return c.Next() }, recover.New())
		app.Post("/unread", func(c fiber.Ctx) error { return c.SendStatus(401) })
		app.Post("/part", func(c fiber.Ctx) error { io.CopyN(io.Discard, c.BodyStream(), 3000); return c.SendStatus(400) })
		app.Post("/all", func(c fiber.Ctx) error { io.Copy(io.Discard, c.BodyStream()); return c.SendStatus(200) })
		app.Post("/echo", func(c fiber.Ctx) error {
			return c.SendStream(struct{ io.Reader }{io.LimitReader(c.BodyStream(), 3000)})
		})
		app.Post("/panic", func(c fiber.Ctx) error { panic("x") })
		app.Post("/body", func(c fiber.Ctx) error { return c.Send(c.Body()) })
		app.Post("/timeout", timeout.New(func(c fiber.Ctx) error {
			io.Copy(io.Discard, c.BodyStream())
			return c.SendStatus(200)
		}, timeout.Config{Timeout: 3 * time.Millisecond}))
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			panic(err)
		}
		served := make(chan error, 1)
		go func() { served <- app.Listener(ln, fiber.ListenConfig{DisableStartupMessage: true}) }()
		var stop, down atomic.Bool
		var wg sync.WaitGroup
		for i := range 32 {
			wg.Go(func() {
				for id := 0; !stop.Load(); id++ {
					c, err := net.Dial("tcp4", ln.Addr().String())
					if err != nil {
						return
					}
					c.SetDeadline(time.Now().Add(8 * time.Second))
					size := []int{1, 5000, 100 << 10, 1 << 20}[rand.IntN(4)]
					body, a := fmt.Sprintf("Content-Length: %d\r\n\r\n", size), strings.Repeat("a", size)
					if i%2 == 0 {
						body, a = "Transfer-Encoding: chunked\r\n\r\n", fmt.Sprintf("%x\r\n%s\r\n0\r\n\r\n", size, a)
					}
					path := paths[rand.IntN(len(paths))]
					head := fmt.Sprintf("POST %s HTTP/1.1\r\nHost: a.test\r\nX-Id: %d-%d\r\n", path, i, id)
					switch rand.IntN(8) {
					case 0: // sends on until the server closes the connection
						go io.Copy(io.Discard, c)
						io.WriteString(c, head+"Content-Length: 100000000\r\n\r\n")
						for {
							if _, err := c.Write(make([]byte, 32<<10)); err != nil {
								break
							}
						}
					case 1: // resets the connection
						io.WriteString(c, head+body+a[:len(a)/2])
						c.(*net.TCPConn).SetLinger(0)
					case 2: // closes its side
						io.WriteString(c, head+body+a[:len(a)/2])
						c.(*net.TCPConn).CloseWrite()
						io.Copy(io.Discard, c)
					case 3: // stays silent
						io.WriteString(c, head+body+a[:len(a)/2])
						time.Sleep(time.Duration(rand.IntN(100)) * time.Millisecond)
					default: // sends all of it, twice if the connection stays open
						br := bufio.NewReader(c)
						for range 2 {
							_, werr := io.Copy(c, io.LimitReader(strings.NewReader(head+body+a), int64(len(head)+len(body)+len(a))))
							resp, rerr := http.ReadResponse(br, nil)
							if werr != nil || rerr != nil {
								if !down.Load() && path != "/timeout" {
									atomic.AddInt64(&lost, 1)
									fmt.Println("lost:", path, size, i%2 == 0, werr, rerr)
								}
								break
							}
							io.Copy(io.Discard, resp.Body)
							if got := resp.Header.Get("X-Id"); got != fmt.Sprintf("%d-%d", i, id) && path != "/timeout" {
								fmt.Println("an answer to another request:", got)
								os.Exit(1)
							}
							atomic.AddInt64(&answers, 1)
							if _, err := br.Peek(1); size > 256<<10 && path != "/all" || resp.Close || path == "/timeout" {
								_ = err // the connection ends here
								break
							}
							atomic.AddInt64(&kept, 1)
						}
					}
					c.Close()
				}
			})
		}
		time.Sleep(time.Duration(50+rand.IntN(400)) * time.Millisecond)
		down.Store(true)
		start := time.Now()
		dump := time.AfterFunc(2*time.Second, func() {
			b := make([]byte, 4<<20)
			for _, g := range strings.Split(string(b[:runtime.Stack(b, true)]), "\n\n") {
				if strings.Contains(g, "serveConn") {
					fmt.Println("HELD", strings.ReplaceAll(g, "\n", " ~ "))
				}
			}
		})
		if err := app.ShutdownWithTimeout(20 * time.Second); err != nil {
			fmt.Println("shutdown:", err)
			os.Exit(1)
		}
		dump.Stop()
		worst = max(worst, time.Since(start))
		stop.Store(true)
		if err := <-served; err != nil {
			fmt.Println("listener:", err)
			os.Exit(1)
		}
		wg.Wait()
	}
	fmt.Printf("%d rounds, %d answers read, %d lost, %d connections went on, longest shutdown %v\n", rounds, answers, lost, kept, worst.Round(time.Millisecond))
	if lost > 0 {
		os.Exit(1)
	}
}
