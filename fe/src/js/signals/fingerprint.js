// Collects the FingerprintJS signals, sent in the X-Argus-Fingerprint header.
//
// The version is pinned: the visitor ID may change with any library version,
// so the backend compares visitor IDs only between identical versions.
// Values are client-reported: the backend validates them and drops anything
// unexpected. api.js bounds how long requests wait for this collection.

const FINGERPRINTJS = "https://cdn.jsdelivr.net/npm/@fingerprintjs/fingerprintjs@5.3.0/dist/fp.esm.js";

// Components describing the device rather than the browser. Mirrors
// deviceComponents in be/src/server/handler/browser/fingerprint.go.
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
      // Components that failed carry "error" instead of "value": not sent.
      if (components[name] && "value" in components[name]) device[name] = components[name].value;
    }

    const value = JSON.stringify({ visitorId, version, components: device });
    // Header values must be printable ASCII, or fetch would reject the request.
    return /^[\x20-\x7e]*$/.test(value) ? value : null;
  } catch {
    return null;
  }
}
