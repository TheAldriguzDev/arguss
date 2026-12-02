// Small helper for calling the Argus backend.

import { getLocalId, initIdentifiers } from "./signals/storage.js";
import { getFingerprint } from "./signals/fingerprint.js";

export const API_URL = "http://localhost:3000";

// FingerprintJS result, null until collected or when unavailable.
let fingerprint = null;

// Builds the request headers. The local storage identifier and the fingerprint
// travel in headers, independent of the JSON payload; the device cookie is
// sent by the browser.
function headers(body) {
  const result = {};
  const localId = getLocalId();

  if (body !== undefined) result["Content-Type"] = "application/json";
  if (localId) result["X-Argus-Local-ID"] = localId;
  if (fingerprint) result["X-Argus-Fingerprint"] = fingerprint;

  return result;
}

// Calls the backend (POST by default), sending and receiving cookies. Does not
// wait for browser identification, so /browser/init itself can use it.
// Returns { ok, status, data }; status is 0 when the server is unreachable.
async function request(path, body, method = "POST") {
  try {
    const res = await fetch(API_URL + path, {
      method,
      credentials: "include",
      headers: headers(body),
      body: body === undefined ? undefined : JSON.stringify(body),
    });
    const data = await res.json().catch(() => ({}));
    return { ok: res.ok, status: res.status, data };
  } catch {
    return { ok: false, status: 0, data: {} };
  }
}

// Longest wait for the optional fingerprint before a request is sent without
// it (slow or unreachable CDN, slow device). Collection keeps running, so
// later requests carry the fingerprint once it is available.
const FINGERPRINT_TIMEOUT_MS = 2000;

// Resolves when the promise settles or after ms milliseconds, whichever is
// first. Never rejects.
function settleWithin(promise, ms) {
  return new Promise((resolve) => {
    const timer = setTimeout(resolve, ms);
    promise.finally(() => { clearTimeout(timer); resolve(); });
  });
}

// Browser identification and fingerprinting start once per page load, as soon
// as this module is imported, and run in parallel. Neither rejects. Requests
// wait for the identifiers (required by the backend) and for the fingerprint
// at most FINGERPRINT_TIMEOUT_MS (optional).
const fingerprintCollected = getFingerprint().then((value) => { fingerprint = value; });
const ready = Promise.all([
  initIdentifiers(request),
  settleWithin(fingerprintCollected, FINGERPRINT_TIMEOUT_MS),
]);

// POSTs to the backend after browser identification and, within the timeout,
// fingerprinting, so every request carries up-to-date signals.
export async function post(path, body) {
  await ready;
  return request(path, body);
}

// GETs from the backend after browser identification and, within the timeout, fingerprinting.
export async function get(path) {
  await ready;
  return request(path, undefined, "GET");
}

// The fingerprint header value sent with requests, or null when FingerprintJS
// was unavailable (shown on the honeypage).
export function sentFingerprint() {
  return fingerprint;
}

// Turns a failed response into a message suitable for the user.
export function errorMessage({ status, data }) {
  if (status === 0) return "Unable to reach the server. Please try again later.";
  if (status === 400) return "Please check the information you entered and try again.";
  if (status === 429) return "Too many attempts. Please wait a moment and try again.";
  if (status >= 500) return "Something went wrong. Please try again later.";
  return data.error || "Something went wrong. Please try again.";
}
