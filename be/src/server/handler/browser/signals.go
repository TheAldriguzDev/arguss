package browser

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"

	"argus_be/src/database/models"

	"github.com/gofiber/fiber/v2"
)

// FingerprintHeader carries the FingerprintJS result as JSON:
// {"visitorId": "...", "version": "...", "components": {"name": value}}.
const FingerprintHeader = "X-Argus-Fingerprint"

// DeviceComponents are the FingerprintJS components describing the device
// rather than the browser, so they usually survive a change of browser.
// Mirrored in fe/src/js/signals/fingerprint.js.
var DeviceComponents = []string{
	"screenResolution", "colorDepth", "colorGamut", "hardwareConcurrency",
	"timezone", "platform", "touchSupport",
}

const maxFingerprintSize = 4096

var visitorIDPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

type fingerprint struct {
	VisitorID  string                     `json:"visitorId"`
	Version    string                     `json:"version"`
	Components map[string]json.RawMessage `json:"components"`
}

// AddSignals records the network and fingerprint signals of the request on
// the observation. Unlike the identifiers they are optional: FingerprintJS may
// be blocked, so a missing or invalid fingerprint is simply not recorded.
func AddSignals(c *fiber.Ctx, o *models.Observation) {
	o.IPAddress = optional(c.IP())
	o.UserAgent = optional(c.Get(fiber.HeaderUserAgent))
	o.AcceptLanguage = optional(c.Get(fiber.HeaderAcceptLanguage))

	var fp fingerprint
	raw := c.Get(FingerprintHeader)
	if len(raw) > maxFingerprintSize || json.Unmarshal([]byte(raw), &fp) != nil || !visitorIDPattern.MatchString(fp.VisitorID) {
		return
	}

	components := map[string]json.RawMessage{}
	for _, name := range DeviceComponents {
		if value, ok := fp.Components[name]; ok {
			components[name] = value
		}
	}

	o.FingerprintID = &fp.VisitorID
	o.FingerprintVersion = optional(fp.Version)
	o.FingerprintComponents = components
	o.DeviceHash = deviceHash(components)
}

// deviceHash returns the SHA-256 of the device components, or nil if there are
// none. json.Marshal sorts the keys and compacts the values, so equal
// components always give the same hash.
func deviceHash(components map[string]json.RawMessage) *string {
	data, err := json.Marshal(components)
	if err != nil || len(components) == 0 {
		return nil
	}
	sum := sha256.Sum256(data)
	return optional(hex.EncodeToString(sum[:]))
}

// optional stores an empty string as NULL.
func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
