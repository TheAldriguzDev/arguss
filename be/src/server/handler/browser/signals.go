package browser

import (
	"argus_be/src/database/models"

	"github.com/gofiber/fiber/v2"
)

// AddSignals records the network and fingerprint signals of the request on
// the observation. Unlike the identifiers they are optional: FingerprintJS may
// be blocked and the client address may be unattributable, so missing,
// invalid or unreliable values are simply not recorded and never reject the
// request. All of them are client-reported (or proxy-reported) correlation
// signals, never authenticated device identifiers.
func AddSignals(c *fiber.Ctx, o *models.Observation) {
	o.IPAddress = clientIP(c)
	o.UserAgent = headerValue(c, fiber.HeaderUserAgent, maxUserAgentLength)
	o.AcceptLanguage = headerValue(c, fiber.HeaderAcceptLanguage, maxAcceptLanguageLength)

	fp := ParseFingerprint(c.Get(FingerprintHeader))
	o.FingerprintID, o.FingerprintVersion = fp.VisitorID, fp.Version
	if len(fp.Components) > 0 {
		o.FingerprintComponents = fp.Components
	}
	o.DeviceHash = fp.DeviceHash
}

// optional stores an empty string as NULL.
func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
