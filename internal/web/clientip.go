package web

import (
	"net"
	"strings"

	"github.com/gofiber/fiber/v2"
)

// clientIP is the rate-limit key. With PROXY_HEADER=X-Forwarded-For it takes the right-most valid
// hop, the one the nearest proxy appended: Fiber's c.IP() returns the first hop, which the client
// writes itself, so rotating it would give every request a fresh limiter bucket. Single-value
// headers such as CF-Connecting-IP (set by Cloudflare, overwriting any client value) use c.IP().
func clientIP(c *fiber.Ctx, proxyHeader string) string {
	if !strings.EqualFold(proxyHeader, fiber.HeaderXForwardedFor) {
		return c.IP()
	}
	hops := strings.Split(c.Get(fiber.HeaderXForwardedFor), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		if ip := net.ParseIP(strings.TrimSpace(hops[i])); ip != nil {
			return ip.String()
		}
	}
	return c.Context().RemoteIP().String()
}
