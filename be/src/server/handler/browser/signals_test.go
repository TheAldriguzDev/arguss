package browser

import (
	"net/http/httptest"
	"strings"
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

// fullComponents are the seven supported components of a typical laptop.
const fullComponents = `{"screenResolution":[1512,982],"colorDepth":30,"colorGamut":"p3","hardwareConcurrency":8,` +
	`"timezone":"Europe/Rome","platform":"MacIntel","touchSupport":{"maxTouchPoints":0,"touchEvent":false,"touchStart":false}}`

// payload builds a fingerprint header with the given components JSON.
func payload(version, components string) string {
	return `{"visitorId":"` + visitorID + `","version":"` + version + `","components":` + components + `}`
}

func TestAddSignals(t *testing.T) {
	o := signals(t, payload("5.3.0", strings.Replace(fullComponents, `"colorDepth"`, `"canvas":"x","colorDepth"`, 1)))
	// The test request comes from 0.0.0.0, which is not a client address.
	if o.IPAddress != nil || *o.UserAgent != "Chrome" || *o.AcceptLanguage != "it-IT" {
		t.Fatalf("network signals %v %v %v", o.IPAddress, o.UserAgent, o.AcceptLanguage)
	}
	if *o.FingerprintID != visitorID || *o.FingerprintVersion != "5.3.0" || o.DeviceHash == nil {
		t.Fatalf("fingerprint %+v", o)
	}
	// Only the supported components are kept.
	if len(o.FingerprintComponents) != 7 || o.FingerprintComponents["canvas"] != nil {
		t.Fatalf("components %s", o.FingerprintComponents)
	}
}

// A missing or malformed fingerprint is not recorded, and never rejects the request.
func TestAddSignalsInvalidFingerprint(t *testing.T) {
	for _, header := range []string{
		"", "not json", "[]", "null", `"text"`, `{}`,
		`{"visitorId":"short","version":"5.3.0"}`,
		`{"visitorId":42,"version":"5.3.0","components":"x"}`,
	} {
		o := signals(t, header)
		if o.FingerprintID != nil || o.FingerprintVersion != nil || o.DeviceHash != nil || o.FingerprintComponents != nil {
			t.Fatalf("%.60q: fingerprint recorded %+v", header, o)
		}
		if o.UserAgent == nil {
			t.Fatalf("%.60q: other signals lost", header)
		}
	}
}

// Oversized headers are ignored as a whole (checked on the parser: the
// server's default header buffer would reject the request first).
func TestParseFingerprintOversized(t *testing.T) {
	header := payload("5.3.0", fullComponents)
	header = header[:len(header)-1] + `,"padding":"` + strings.Repeat("x", maxFingerprintSize) + `"}`
	if fp := ParseFingerprint(header); fp.VisitorID != nil || fp.DeviceHash != nil || len(fp.Components) != 0 {
		t.Fatalf("got %+v", fp)
	}
}

func TestParseFingerprintVisitorID(t *testing.T) {
	cases := []struct {
		name, header string
		ok           bool
	}{
		{"valid", payload("5.3.0", "{}"), true},
		{"missing version", `{"visitorId":"` + visitorID + `"}`, false},
		{"null version", `{"visitorId":"` + visitorID + `","version":null}`, false},
		{"numeric version", `{"visitorId":"` + visitorID + `","version":5}`, false},
		{"malformed version", payload("5.3", "{}"), false},
		{"prerelease version", payload("5.3.0-beta", "{}"), false},
		{"uppercase visitor ID", strings.Replace(payload("5.3.0", "{}"), visitorID, strings.ToUpper(visitorID), 1), false},
		{"short visitor ID", strings.Replace(payload("5.3.0", "{}"), visitorID, visitorID[:31], 1), false},
	}
	for _, tc := range cases {
		fp := ParseFingerprint(tc.header)
		if (fp.VisitorID != nil) != tc.ok || (fp.Version != nil) != tc.ok {
			t.Errorf("%s: visitor=%v version=%v, want recorded=%v", tc.name, fp.VisitorID, fp.Version, tc.ok)
		}
	}
}

func TestParseComponents(t *testing.T) {
	cases := []struct {
		name, value string
		want        string // canonical JSON, "" when invalid
	}{
		{"screenResolution", `[1920,1080]`, `[1920,1080]`},
		{"screenResolution", `[1920.0, 1080]`, `[1920,1080]`},
		{"screenResolution", `[1920,null]`, ""},
		{"screenResolution", `[1920]`, ""},
		{"screenResolution", `[0,1080]`, ""},
		{"screenResolution", `[1920.5,1080]`, ""},
		{"screenResolution", `"1920x1080"`, ""},
		{"colorDepth", `24`, `24`},
		{"colorDepth", `0`, ""},
		{"colorDepth", `"24"`, ""},
		{"colorDepth", `null`, ""},
		{"colorGamut", `"p3"`, `"p3"`},
		{"colorGamut", `"P3"`, ""},
		{"colorGamut", `"cmyk"`, ""},
		{"hardwareConcurrency", `8`, `8`},
		{"hardwareConcurrency", `-1`, ""},
		{"hardwareConcurrency", `100000`, ""},
		{"hardwareConcurrency", `true`, ""},
		{"timezone", `"Europe/Rome"`, `"Europe/Rome"`},
		{"timezone", `"UTC+1"`, `"UTC+1"`},
		{"timezone", `""`, ""},
		{"timezone", `"Europe/Rome; DROP"`, ""},
		{"platform", `"Linux x86_64"`, `"Linux x86_64"`},
		{"platform", `""`, ""},
		{"platform", `" "`, ""},
		{"platform", `"` + strings.Repeat("x", 65) + `"`, ""},
		{"touchSupport", `{"touchStart":false,"maxTouchPoints":5,"touchEvent":true}`, `{"maxTouchPoints":5,"touchEvent":true,"touchStart":false}`},
		{"touchSupport", `{"maxTouchPoints":5,"touchEvent":true}`, ""},
		{"touchSupport", `{"maxTouchPoints":5,"touchEvent":true,"touchStart":false,"x":1}`, ""},
		{"touchSupport", `{"maxTouchPoints":"5","touchEvent":true,"touchStart":false}`, ""},
		{"touchSupport", `null`, ""},
		{"canvas", `"anything"`, ""}, // unsupported: ignored
	}
	for _, tc := range cases {
		got := parseComponents([]byte(`{"` + tc.name + `":` + tc.value + `}`))
		if string(got[tc.name]) != tc.want || len(got) > 1 {
			t.Errorf("%s=%s: got %s, want %q", tc.name, tc.value, got, tc.want)
		}
	}
	// Components that are not an object are ignored as a whole.
	for _, raw := range []string{``, `null`, `[]`, `"x"`} {
		if got := parseComponents([]byte(raw)); len(got) != 0 {
			t.Errorf("%q: got %s", raw, got)
		}
	}
}

// without removes the named components from fullComponents.
func without(names ...string) string {
	components := parseComponents([]byte(fullComponents))
	for _, name := range names {
		delete(components, name)
	}
	out := "{"
	for name, value := range components {
		if out != "{" {
			out += ","
		}
		out += `"` + name + `":` + string(value)
	}
	return out + "}"
}

func TestDeviceHashRequirements(t *testing.T) {
	cases := []struct {
		name       string
		components string
		hashed     bool
	}{
		{"all seven", fullComponents, true},
		{"five, every group", without("colorGamut", "touchSupport"), true},
		{"six without hardware concurrency", without("hardwareConcurrency"), true},
		{"only the timezone", `{"timezone":"Europe/Rome"}`, false},
		{"four components", without("colorGamut", "touchSupport", "colorDepth"), false},
		{"no screen resolution", without("screenResolution"), false},
		{"no hardware group", without("hardwareConcurrency", "touchSupport"), false},
		{"no system group", without("timezone", "platform"), false},
		{"five, one invalid", strings.Replace(without("colorGamut", "touchSupport"), `"colorDepth":30`, `"colorDepth":"30"`, 1), false},
		{"empty", `{}`, false},
	}
	for _, tc := range cases {
		fp := ParseFingerprint(payload("5.3.0", tc.components))
		if (fp.DeviceHash != nil) != tc.hashed {
			t.Errorf("%s: hash=%v, want hashed=%v (components %s)", tc.name, fp.DeviceHash, tc.hashed, fp.Components)
		}
	}
}

func TestDeviceHashDeterministic(t *testing.T) {
	base := ParseFingerprint(payload("5.3.0", fullComponents)).DeviceHash
	// Component order, formatting, unsupported components and number
	// spelling (8 vs 8.0) never change the hash.
	reordered := `{ "touchSupport": {"touchStart":false,"touchEvent":false,"maxTouchPoints":0}, "platform": "MacIntel",
		"timezone": "Europe/Rome", "hardwareConcurrency": 8.0, "colorGamut": "p3", "colorDepth": 30,
		"screenResolution": [1512, 982], "canvas": "ignored" }`
	same := ParseFingerprint(payload("5.3.0", reordered)).DeviceHash
	// The hash is independent of the FingerprintJS version and visitor ID.
	otherVersion := ParseFingerprint(`{"visitorId":"ffffffffffffffffffffffffffffffff","version":"4.6.2","components":` + fullComponents + `}`).DeviceHash
	// Any value changes it.
	otherTimezone := ParseFingerprint(payload("5.3.0", strings.Replace(fullComponents, "Europe/Rome", "UTC", 1))).DeviceHash

	if base == nil || same == nil || otherVersion == nil || otherTimezone == nil {
		t.Fatal("missing hash")
	}
	if *same != *base || *otherVersion != *base || *otherTimezone == *base {
		t.Fatalf("base=%s same=%s otherVersion=%s otherTimezone=%s", *base, *same, *otherVersion, *otherTimezone)
	}
	if len(*base) != 64 {
		t.Fatalf("not a hex SHA-256: %s", *base)
	}
}

// Invalid components are dropped without affecting the visitor ID, and a
// valid visitor ID is kept without components.
func TestParseFingerprintPartsAreIndependent(t *testing.T) {
	fp := ParseFingerprint(payload("5.3.0", `{"screenResolution":"broken","timezone":"Europe/Rome"}`))
	if fp.VisitorID == nil || fp.DeviceHash != nil || len(fp.Components) != 1 {
		t.Fatalf("got %+v", fp)
	}
	fp = ParseFingerprint(`{"visitorId":"bad","components":` + fullComponents + `}`)
	if fp.VisitorID != nil || fp.Version != nil || fp.DeviceHash == nil || len(fp.Components) != 7 {
		t.Fatalf("got %+v", fp)
	}
}
