package browser

import (
	"net"
	"net/netip"
	"strings"
	"testing"

	"argus_be/src/config"

	"github.com/gofiber/fiber/v2"
	"github.com/valyala/fasthttp"
)

// requestFrom returns the client IP recorded for a request from the peer with
// the given X-Forwarded-For headers, under the trusted proxies.
func requestFrom(t *testing.T, peer string, trusted string, forwarded ...string) *string {
	t.Helper()
	proxies := []netip.Prefix{}
	for _, p := range strings.Fields(trusted) {
		proxies = append(proxies, netip.MustParsePrefix(p))
	}
	previous := config.TrustedProxies
	config.TrustedProxies = proxies
	t.Cleanup(func() { config.TrustedProxies = previous })

	app := fiber.New()
	ctx := &fasthttp.RequestCtx{}
	ctx.SetRemoteAddr(&net.TCPAddr{IP: net.ParseIP(peer), Port: 4321})
	for _, value := range forwarded {
		ctx.Request.Header.Add(fiber.HeaderXForwardedFor, value)
	}
	c := app.AcquireCtx(ctx)
	defer app.ReleaseCtx(c)
	return clientIP(c)
}

func TestClientIP(t *testing.T) {
	cases := []struct {
		name, peer, trusted string
		forwarded           []string
		want                string // "" when unreliable
	}{
		{"public peer, no proxy", "203.0.113.7", "", nil, "203.0.113.7"},
		{"public IPv6 peer", "2001:db8::7", "", nil, "2001:db8::7"},
		{"IPv4-mapped peer", "::ffff:203.0.113.7", "", nil, "203.0.113.7"},
		{"loopback peer (local proxy or local client)", "127.0.0.1", "", nil, ""},
		{"IPv6 loopback", "::1", "", nil, ""},
		{"private peer (LAN, container network)", "10.0.0.5", "", nil, ""},
		{"unspecified peer (in-memory test request)", "0.0.0.0", "", nil, ""},
		{"link-local peer", "169.254.1.1", "", nil, ""},
		// Forwarding headers from an untrusted peer are ignored.
		{"spoofed header, untrusted peer", "203.0.113.7", "", []string{"198.51.100.9"}, "203.0.113.7"},
		{"spoofed header, untrusted loopback peer", "127.0.0.1", "", []string{"198.51.100.9"}, ""},
		// Trusted proxy: the rightmost untrusted entry is the client.
		{"trusted proxy", "127.0.0.1", "127.0.0.1/32", []string{"198.51.100.9"}, "198.51.100.9"},
		{"client-prepended entry ignored", "127.0.0.1", "127.0.0.1/32", []string{"1.1.1.1, 198.51.100.9"}, "198.51.100.9"},
		{"chain of trusted proxies", "10.0.0.2", "10.0.0.0/8", []string{"198.51.100.9, 10.0.0.1", "10.0.0.3"}, "198.51.100.9"},
		{"trusted proxy without header", "127.0.0.1", "127.0.0.1/32", nil, ""},
		{"trusted proxy, malformed entry", "127.0.0.1", "127.0.0.1/32", []string{"198.51.100.9, unknown"}, ""},
		{"trusted proxy, entry with port", "127.0.0.1", "127.0.0.1/32", []string{"198.51.100.9:443"}, ""},
		{"trusted proxy, private client", "127.0.0.1", "127.0.0.1/32", []string{"192.168.1.20"}, ""},
		{"trusted proxy, only trusted entries", "127.0.0.1", "127.0.0.1/32 10.0.0.0/8", []string{"10.0.0.1"}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := requestFrom(t, tc.peer, tc.trusted, tc.forwarded...)
			if (got == nil) != (tc.want == "") || (got != nil && *got != tc.want) {
				t.Fatalf("got %v want %q", got, tc.want)
			}
		})
	}
}

func TestHeaderValue(t *testing.T) {
	cases := []struct {
		name, value string
		ok          bool
	}{
		{"typical", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)", true},
		{"empty", "", false},
		{"too long", strings.Repeat("a", maxUserAgentLength+1), false},
		{"non-ASCII", "Mozilla/5.0 é", false},
	}
	for _, tc := range cases {
		app := fiber.New()
		ctx := &fasthttp.RequestCtx{}
		ctx.Request.Header.Set(fiber.HeaderUserAgent, tc.value)
		c := app.AcquireCtx(ctx)
		got := headerValue(c, fiber.HeaderUserAgent, maxUserAgentLength)
		app.ReleaseCtx(c)
		if (got != nil) != tc.ok {
			t.Errorf("%s: got %v", tc.name, got)
		}
	}
}
