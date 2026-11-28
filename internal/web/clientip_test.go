package web

import (
	"io"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
)

func ipFor(t *testing.T, proxyHeader string, headers map[string]string) string {
	t.Helper()
	app := fiber.New(fiber.Config{ProxyHeader: proxyHeader, EnableIPValidation: true})
	app.Get("/", func(c *fiber.Ctx) error { return c.SendString(clientIP(c, proxyHeader)) })
	req := httptest.NewRequest("GET", "/", nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	return string(body)
}

func TestClientIPUsesRightMostForwardedHop(t *testing.T) {
	got := ipFor(t, "X-Forwarded-For", map[string]string{"X-Forwarded-For": "1.1.1.1, 203.0.113.9"})
	if got != "203.0.113.9" {
		t.Fatalf("got %q, want the hop the proxy appended", got)
	}
	got = ipFor(t, "x-forwarded-for", map[string]string{"X-Forwarded-For": "203.0.113.9, not-an-ip"})
	if got != "203.0.113.9" {
		t.Fatalf("invalid trailing hop: got %q", got)
	}
}

func TestClientIPSingleValueHeader(t *testing.T) {
	got := ipFor(t, "CF-Connecting-IP", map[string]string{"CF-Connecting-IP": "198.51.100.4", "X-Forwarded-For": "9.9.9.9"})
	if got != "198.51.100.4" {
		t.Fatalf("got %q", got)
	}
	if got := ipFor(t, "", map[string]string{"X-Forwarded-For": "9.9.9.9"}); got == "9.9.9.9" {
		t.Fatal("without PROXY_HEADER the header must be ignored")
	}
}
