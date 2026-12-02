package browser

import (
	"net/netip"
	"regexp"
	"strings"

	"argus_be/src/config"

	"github.com/gofiber/fiber/v2"
)

// Upper bounds of the stored HTTP headers; longer values are not recorded.
const (
	maxUserAgentLength      = 512
	maxAcceptLanguageLength = 256
)

// Stored header values are printable ASCII.
var headerPattern = regexp.MustCompile(`^[\x20-\x7e]+$`)

// clientIP returns the client address when it can be attributed reliably,
// otherwise nil (the IP is then never evidence).
//
// The client is the TCP peer, unless the peer is one of config.TrustedProxies:
// then X-Forwarded-For is read from the right, skipping trusted proxies, and
// the first other address is the client. Entries left of it were written by
// the client itself and are never trusted. X-Forwarded-For from an untrusted
// peer is ignored.
//
// The address is unreliable when it is missing or malformed, or not a public
// unicast address: loopback, private, link-local and unspecified addresses
// are a local client, a proxy or a container network, not a client network.
func clientIP(c *fiber.Ctx) *string {
	client, ok := netip.AddrFromSlice(c.Context().RemoteIP())
	client = client.Unmap()
	if ok && trustedProxy(client) {
		client, ok = forwardedClient(c)
	}
	if !ok || !publicAddress(client) {
		return nil
	}
	return optional(client.String())
}

// forwardedClient returns the rightmost X-Forwarded-For address that is not
// a trusted proxy. A malformed entry reached before it makes the chain
// unreliable.
func forwardedClient(c *fiber.Ctx) (netip.Addr, bool) {
	var hops []string
	for _, value := range c.Request().Header.PeekAll(fiber.HeaderXForwardedFor) {
		hops = append(hops, strings.Split(string(value), ",")...)
	}
	for i := len(hops) - 1; i >= 0; i-- {
		addr, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			return netip.Addr{}, false
		}
		if addr = addr.Unmap(); !trustedProxy(addr) {
			return addr, true
		}
	}
	return netip.Addr{}, false
}

// trustedProxy reports whether the address is a configured reverse proxy.
func trustedProxy(addr netip.Addr) bool {
	for _, prefix := range config.TrustedProxies {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// publicAddress reports whether the address can identify a client network.
func publicAddress(addr netip.Addr) bool {
	return addr.IsValid() && addr.IsGlobalUnicast() && !addr.IsPrivate()
}

// headerValue returns the request header when present, printable ASCII and
// at most limit bytes long, otherwise nil.
func headerValue(c *fiber.Ctx, name string, limit int) *string {
	value := c.Get(name)
	if len(value) > limit || !headerPattern.MatchString(value) {
		return nil
	}
	return optional(value)
}
