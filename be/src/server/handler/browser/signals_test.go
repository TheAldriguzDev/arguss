package browser

import (
	"net/http/httptest"
	"testing"

	"argus_be/src/database/models"

	"github.com/gofiber/fiber/v2"
)

// signals runs AddSignals on a request with the given fingerprint header.
func signals(t *testing.T, header string) models.Observation {
	t.Helper()
	var o models.Observation
	app := fiber.New()
	app.Get("/", func(c *fiber.Ctx) error {
		AddSignals(c, &o)
		return nil
	})
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("User-Agent", "Chrome")
	req.Header.Set("Accept-Language", "it-IT")
	if header != "" {
		req.Header.Set(FingerprintHeader, header)
	}
	if _, err := app.Test(req); err != nil {
		t.Fatal(err)
	}
	return o
}

const visitorID = "0123456789abcdef0123456789abcdef"

func TestAddSignals(t *testing.T) {
	o := signals(t, `{"visitorId":"`+visitorID+`","version":"5.3.0","components":{"timezone":"Europe/Rome","canvas":"x","screenResolution":[1512, 982]}}`)
	if o.IPAddress == nil || *o.UserAgent != "Chrome" || *o.AcceptLanguage != "it-IT" {
		t.Fatalf("network signals %v %v %v", o.IPAddress, o.UserAgent, o.AcceptLanguage)
	}
	if *o.FingerprintID != visitorID || *o.FingerprintVersion != "5.3.0" || o.DeviceHash == nil {
		t.Fatalf("fingerprint %+v", o)
	}
	// Only the device components are kept.
	if len(o.FingerprintComponents) != 2 || o.FingerprintComponents["canvas"] != nil {
		t.Fatalf("components %s", o.FingerprintComponents)
	}

	// Formatting and key order do not change the device hash; values do.
	same := signals(t, `{"visitorId":"`+visitorID+`","components":{"screenResolution":[1512,982],"timezone":"Europe/Rome"}}`)
	other := signals(t, `{"visitorId":"`+visitorID+`","components":{"screenResolution":[1512,982],"timezone":"UTC"}}`)
	if *same.DeviceHash != *o.DeviceHash || *other.DeviceHash == *o.DeviceHash {
		t.Fatal("device hash must depend only on the component values")
	}
}

// A missing or invalid fingerprint is not recorded, but never rejects the request.
func TestAddSignalsInvalidFingerprint(t *testing.T) {
	for _, header := range []string{"", "not json", `{"visitorId":"short"}`, `{"visitorId":"` + visitorID + `","components":{"x":1}}`} {
		o := signals(t, header)
		if header == `{"visitorId":"`+visitorID+`","components":{"x":1}}` {
			if o.FingerprintID == nil || o.DeviceHash != nil {
				t.Fatalf("%s: valid visitor ID without device components: %+v", header, o)
			}
			continue
		}
		if o.FingerprintID != nil || o.DeviceHash != nil || o.FingerprintComponents != nil {
			t.Fatalf("%q: fingerprint recorded %+v", header, o)
		}
	}
}
