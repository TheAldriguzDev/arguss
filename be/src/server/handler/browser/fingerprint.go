package browser

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"regexp"
)

// FingerprintHeader carries the FingerprintJS result as JSON:
// {"visitorId": "...", "version": "...", "components": {"name": value}}.
const FingerprintHeader = "X-Argus-Fingerprint"

// maxFingerprintSize bounds the header; larger values are ignored.
const maxFingerprintSize = 4096

var (
	// FingerprintJS visitor IDs are 32 lowercase hexadecimal characters.
	visitorIDPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)
	// Library versions are plain major.minor.patch numbers ("5.3.0").
	versionPattern = regexp.MustCompile(`^[0-9]{1,4}\.[0-9]{1,4}\.[0-9]{1,4}$`)
	// IANA names ("Europe/Rome", "America/Argentina/Buenos_Aires") or the
	// library's offset fallback ("UTC+1", "UTC-5").
	timezonePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_+\-/]{0,63}$`)
	// navigator.platform values ("MacIntel", "Win32", "Linux x86_64").
	platformPattern = regexp.MustCompile(`^[\x21-\x7e][\x20-\x7e]{0,63}$`)
)

// Component groups: the device hash needs every group (see deviceHash).
const (
	groupDisplay  = "display"
	groupHardware = "hardware"
	groupSystem   = "system"
)

// deviceComponents are the supported FingerprintJS components, describing the
// device rather than the browser, with their group and validator. Any other
// component is ignored. Mirrored in fe/src/js/signals/fingerprint.js.
var deviceComponents = []struct {
	name, group string
	parse       func(json.RawMessage) (any, bool)
}{
	{"screenResolution", groupDisplay, parseScreenResolution},
	{"colorDepth", groupDisplay, parseInteger(1, 64)},
	{"colorGamut", groupDisplay, parseEnum("srgb", "p3", "rec2020")},
	{"hardwareConcurrency", groupHardware, parseInteger(1, 1024)},
	{"touchSupport", groupHardware, parseTouchSupport},
	{"timezone", groupSystem, parseText(timezonePattern)},
	{"platform", groupSystem, parseText(platformPattern)},
}

// Minimum evidence for a device hash. The seven components have little
// information each (most desktops share colorDepth 24, no touch, MacIntel or
// Win32...), so a hash of a few of them would link unrelated devices.
const (
	// At least 5 of the 7 supported components must be valid.
	MinDeviceHashComponents = 5
	// The screen resolution, the most distinctive component, is required.
	requiredDeviceComponent = "screenResolution"
)

// deviceHashScheme versions the hash input (canonical component encoding and
// algorithm). Changing either must change the scheme, so hashes of different
// schemes never match.
const deviceHashScheme = "argus-device-hash-v1"

// Fingerprint is the validated FingerprintJS evidence of a request. Each part
// is nil (or empty) when missing or invalid, independently of the others.
type Fingerprint struct {
	// Recorded only together with a valid library version: visitor IDs of
	// different versions are not comparable.
	VisitorID, Version *string
	// Valid supported components, in their canonical JSON encoding.
	Components map[string]json.RawMessage
	// Set only when the components meet the minimum requirements.
	DeviceHash *string
}

// ParseFingerprint validates the fingerprint header. Malformed, oversized or
// incomplete data is dropped part by part and never produces evidence.
func ParseFingerprint(header string) Fingerprint {
	var payload struct {
		VisitorID  json.RawMessage `json:"visitorId"`
		Version    json.RawMessage `json:"version"`
		Components json.RawMessage `json:"components"`
	}
	if header == "" || len(header) > maxFingerprintSize || json.Unmarshal([]byte(header), &payload) != nil {
		return Fingerprint{}
	}

	fp := Fingerprint{Components: parseComponents(payload.Components)}
	fp.DeviceHash = deviceHash(fp.Components)

	visitorID, okID := parseString(payload.VisitorID)
	version, okVersion := parseString(payload.Version)
	if okID && okVersion && visitorIDPattern.MatchString(visitorID) && versionPattern.MatchString(version) {
		fp.VisitorID, fp.Version = &visitorID, &version
	}
	return fp
}

// parseComponents returns the valid supported components re-encoded in their
// canonical form, so equal values always have equal bytes.
func parseComponents(raw json.RawMessage) map[string]json.RawMessage {
	var received map[string]json.RawMessage
	components := map[string]json.RawMessage{}
	if json.Unmarshal(raw, &received) != nil {
		return components
	}
	for _, c := range deviceComponents {
		value, ok := c.parse(received[c.name])
		if !ok {
			continue
		}
		if encoded, err := json.Marshal(value); err == nil {
			components[c.name] = encoded
		}
	}
	return components
}

// deviceHash returns the SHA-256 of the scheme and the canonical components,
// or nil when they are insufficient: fewer than MinDeviceHashComponents, no
// screen resolution, or a group (display, hardware, system) missing.
// json.Marshal sorts the keys, so the order of the components never matters.
func deviceHash(components map[string]json.RawMessage) *string {
	groups := map[string]bool{}
	for _, c := range deviceComponents {
		if components[c.name] != nil {
			groups[c.group] = true
		}
	}
	if len(components) < MinDeviceHashComponents || components[requiredDeviceComponent] == nil || len(groups) < 3 {
		return nil
	}

	data, err := json.Marshal(components)
	if err != nil {
		return nil
	}
	sum := sha256.Sum256(append([]byte(deviceHashScheme+"\n"), data...))
	return optional(hex.EncodeToString(sum[:]))
}

// parseScreenResolution accepts [width, height] in pixels.
func parseScreenResolution(raw json.RawMessage) (any, bool) {
	var size []json.RawMessage
	if json.Unmarshal(raw, &size) != nil || len(size) != 2 {
		return nil, false
	}
	width, okWidth := parseNumber(size[0], 1, 20000)
	height, okHeight := parseNumber(size[1], 1, 20000)
	return []int{width, height}, okWidth && okHeight
}

// parseTouchSupport accepts exactly {maxTouchPoints, touchEvent, touchStart}.
func parseTouchSupport(raw json.RawMessage) (any, bool) {
	var touch struct {
		MaxTouchPoints *float64 `json:"maxTouchPoints"`
		TouchEvent     *bool    `json:"touchEvent"`
		TouchStart     *bool    `json:"touchStart"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if raw == nil || decoder.Decode(&touch) != nil || touch.MaxTouchPoints == nil || touch.TouchEvent == nil || touch.TouchStart == nil {
		return nil, false
	}
	points := *touch.MaxTouchPoints
	if points != math.Trunc(points) || points < 0 || points > 256 {
		return nil, false
	}
	return struct {
		MaxTouchPoints int  `json:"maxTouchPoints"`
		TouchEvent     bool `json:"touchEvent"`
		TouchStart     bool `json:"touchStart"`
	}{int(points), *touch.TouchEvent, *touch.TouchStart}, true
}

// parseInteger returns a validator of integers within [low, high].
func parseInteger(low, high int) func(json.RawMessage) (any, bool) {
	return func(raw json.RawMessage) (any, bool) {
		return parseNumber(raw, low, high)
	}
}

// parseEnum returns a validator of the given strings.
func parseEnum(allowed ...string) func(json.RawMessage) (any, bool) {
	return func(raw json.RawMessage) (any, bool) {
		s, ok := parseString(raw)
		for _, a := range allowed {
			if ok && s == a {
				return s, true
			}
		}
		return nil, false
	}
}

// parseText returns a validator of strings matching the pattern.
func parseText(pattern *regexp.Regexp) func(json.RawMessage) (any, bool) {
	return func(raw json.RawMessage) (any, bool) {
		s, ok := parseString(raw)
		return s, ok && pattern.MatchString(s)
	}
}

// parseNumber accepts a JSON number that is an integer within [low, high].
// null, strings and booleans are rejected.
func parseNumber(raw json.RawMessage, low, high int) (int, bool) {
	var n *float64
	if json.Unmarshal(raw, &n) != nil || n == nil || *n != math.Trunc(*n) || *n < float64(low) || *n > float64(high) {
		return 0, false
	}
	return int(*n), true
}

// parseString accepts a JSON string (not null).
func parseString(raw json.RawMessage) (string, bool) {
	var s *string
	if json.Unmarshal(raw, &s) != nil || s == nil {
		return "", false
	}
	return *s, true
}
