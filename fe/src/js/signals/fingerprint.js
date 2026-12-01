// Collects the FingerprintJS signals, sent in the X-Argus-Fingerprint header.
//
// The version is pinned: the visitor ID changes across library versions.

const FINGERPRINTJS = "https://cdn.jsdelivr.net/npm/@fingerprintjs/fingerprintjs@5.3.0/dist/fp.esm.js";

// Components describing the device rather than the browser. Mirrors
// DeviceComponents in be/src/server/handler/browser/signals.go.
const DEVICE_COMPONENTS = [
  "screenResolution", "colorDepth", "colorGamut", "hardwareConcurrency",
  "timezone", "platform", "touchSupport",
];

// Returns the header value, or null when FingerprintJS cannot run (blocked or
// offline): the fingerprint is an optional signal. Never throws.
export async function getFingerprint() {
  try {
    const { load } = await import(FINGERPRINTJS);
    // monitoring: false stops the library from reporting usage to its vendor.
    const agent = await load({ monitoring: false });
    const { visitorId, version, components } = await agent.get();

    const device = {};
    for (const name of DEVICE_COMPONENTS) {
      if (components[name] && "value" in components[name]) device[name] = components[name].value;
    }

    const value = JSON.stringify({ visitorId, version, components: device });
    // Header values must be printable ASCII, or fetch would reject the request.
    return /^[\x20-\x7e]*$/.test(value) ? value : null;
  } catch {
    return null;
  }
}
