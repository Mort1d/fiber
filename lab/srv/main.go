// Command srv is an app with StreamRequestBody whose handlers answer an upload before they have read all of it.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"

	"github.com/gofiber/fiber/v3"
)

// Every client asks for /next after each upload, over the same connection if that stays open.
const page = `<!doctype html><meta charset=utf-8><body><script>
const q = new URLSearchParams(location.search), n = +q.get('n'), mb = +q.get('mb'), tag = q.get('tag'), path = q.get('path');
(async () => {
  await fetch('/report?tag=' + tag + '-open', {method: 'POST', body: '1'});
  const got = {}, body = new Blob([new Uint8Array(mb * 1048576)]);
  for (let i = 0; i < n; i++) {
    const f = new FormData(); f.append('file', body, 'big.bin');
    let k;
    try { const r = await fetch(path, {method: 'POST', body: f}); k = r.status + ' ' + (await r.text()).slice(0, 40); }
    catch (e) { k = 'ERROR ' + e.message; }
    try { const r = await fetch('/next'); await r.text(); k += ' +' + r.status; } catch (e) { k += ' +ERROR'; }
    got[k] = (got[k] || 0) + 1;
  }
  await fetch('/report?tag=' + tag, {method: 'POST', body: JSON.stringify(got)});
})();
</script>`

func main() {
	addr := flag.String("addr", "127.0.0.1:3800", "")
	perIP := flag.Int("perip", 0, "MaxConnsPerIP")
	dir := flag.String("reports", ".", "")
	std := flag.Bool("std", false, "net/http")
	flag.Parse()
	report := func(tag string, b []byte) { os.WriteFile(*dir+"/"+tag+".json", b, 0o644) }
	if *std {
		m := http.NewServeMux()
		m.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, page)
		})
		m.HandleFunc("/report", func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			report(r.URL.Query().Get("tag"), b)
		})
		m.HandleFunc("/next", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "next") })
		m.HandleFunc("/401", func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no token", 401) })
		m.HandleFunc("/400", func(w http.ResponseWriter, r *http.Request) {
			io.CopyN(io.Discard, r.Body, 1<<20)
			http.Error(w, "not a picture", 400)
		})
		m.HandleFunc("/413", func(w http.ResponseWriter, r *http.Request) {
			if _, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20)); err != nil {
				http.Error(w, "too large", 413)
			}
		})
		fmt.Println(http.ListenAndServe(*addr, m))
		return
	}
	app := fiber.New(fiber.Config{StreamRequestBody: true, ErrorHandler: func(c fiber.Ctx, err error) error {
		code := fiber.StatusInternalServerError
		var e *fiber.Error
		if errors.As(err, &e) {
			code = e.Code
		}
		return c.Status(code).JSON(fiber.Map{"error": err.Error()})
	}})
	app.Server().MaxConnsPerIP = *perIP
	app.Get("/page", func(c fiber.Ctx) error { return c.Type("html").SendString(page) })
	app.Post("/report", func(c fiber.Ctx) error { report(c.Query("tag"), bytes.Clone(c.Body())); return nil })
	app.Get("/next", func(c fiber.Ctx) error { return c.SendString("next") })
	// An auth middleware: it does not look at the upload.
	app.Post("/401", func(fiber.Ctx) error { return fiber.NewError(401, "no token") })
	// Looks at the start of the file and does not like it.
	app.Post("/400", func(c fiber.Ctx) error {
		if _, err := io.CopyN(io.Discard, c.BodyStream(), 1<<20); err != nil {
			return err
		}
		return fiber.NewError(400, "not a picture")
	})
	// Reads up to the BodyLimit of 4 MiB.
	app.Post("/413", func(c fiber.Ctx) error {
		if _, err := c.FormFile("file"); errors.Is(err, fiber.ErrRequestEntityTooLarge) {
			return fiber.ErrRequestEntityTooLarge
		}
		c.Body()
		return nil
	})
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		panic(err)
	}
	fmt.Println(app.Listener(ln, fiber.ListenConfig{DisableStartupMessage: true}))
}
