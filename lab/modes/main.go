// Command modes serves /401 over TCP, prefork or a unix socket.
package main

import (
	"os"

	"github.com/gofiber/fiber/v3"
)

func main() {
	app := fiber.New(fiber.Config{StreamRequestBody: true})
	app.Post("/401", func(c fiber.Ctx) error { return c.SendStatus(401) })
	app.Get("/next", func(c fiber.Ctx) error { return c.SendString("next") })
	cfg := fiber.ListenConfig{DisableStartupMessage: true}
	addr := os.Args[1]
	if len(os.Args) > 2 && os.Args[2] == "prefork" {
		cfg.EnablePrefork = true
	}
	if addr[0] == '/' {
		cfg.ListenerNetwork = "unix"
	}
	panic(app.Listen(addr, cfg))
}
