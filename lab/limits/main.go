// Command limits measures how long the server holds a connection after it has answered an upload of 100 MB early.
package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v3"
)

func main() {
	var wg sync.WaitGroup
	for _, tc := range []struct {
		name        string
		readTimeout time.Duration
		every       time.Duration // 0: silent
		leaves      bool
		path        string // "" answers without reading
		shutdown    bool
	}{
		{name: "goes on sending", every: 200 * time.Millisecond},
		{name: "goes on sending, ReadTimeout 3s", every: 200 * time.Millisecond, readTimeout: 3 * time.Second},
		{name: "silent"},
		{name: "closes the connection", leaves: true},
		{name: "goes on sending, Shutdown", every: 200 * time.Millisecond, shutdown: true},
		{name: "silent, a chunked body read to its end", path: "read"},
		{name: "silent, the same with a streamed response", path: "stream"},
		{name: "silent, a small body left unread", path: "small"},
	} {
		wg.Go(func() {
			app := fiber.New(fiber.Config{StreamRequestBody: true, ReadTimeout: tc.readTimeout})
			app.Post("/", func(c fiber.Ctx) error { return c.SendStatus(401) })
			app.Post("/small", func(c fiber.Ctx) error { return c.SendStatus(401) })
			app.Post("/read", func(c fiber.Ctx) error { io.Copy(io.Discard, c.BodyStream()); return c.SendStatus(200) })
			app.Post("/stream", func(c fiber.Ctx) error {
				io.Copy(io.Discard, c.BodyStream())
				return c.SendStream(struct{ io.Reader }{strings.NewReader("ok")})
			})
			ln, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				panic(err)
			}
			go app.Listener(ln, fiber.ListenConfig{DisableStartupMessage: true})
			c, err := net.Dial("tcp4", ln.Addr().String())
			if err != nil {
				panic(err)
			}
			request := " HTTP/1.1\r\nHost: a.test\r\nContent-Length: 100000000\r\n\r\n" + strings.Repeat("a", 8<<10)
			if tc.path != "" {
				request = " HTTP/1.1\r\nHost: a.test\r\nConnection: close\r\nTransfer-Encoding: chunked\r\n\r\n5\r\nhello\r\n0\r\n\r\n"
			}
			io.WriteString(c, "POST /"+tc.path+request)
			resp, err := http.ReadResponse(bufio.NewReader(c), nil)
			if err != nil {
				fmt.Println(tc.name, "lost:", err)
				return
			}
			start := time.Now()
			if tc.leaves {
				c.Close()
			}
			if tc.shutdown {
				go app.Shutdown()
			}
			next := start.Add(tc.every)
			for time.Since(start) < 45*time.Second && app.Server().GetOpenConnectionsCount() > 0 {
				time.Sleep(5 * time.Millisecond)
				if tc.every > 0 && time.Now().After(next) {
					c.Write([]byte("a"))
					next = time.Now().Add(tc.every)
				}
			}
			fmt.Printf("%d, client %s: held for %.1f s\n", resp.StatusCode, tc.name, time.Since(start).Seconds())
		})
	}
	wg.Wait()
}
