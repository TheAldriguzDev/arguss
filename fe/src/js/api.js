// Small helper for calling the Argus backend.

import { getLocalId, initIdentifiers } from "./signals/storage.js";

export const API_URL = "http://localhost:3000";

// Builds the request headers. The local storage identifier travels in a header,
// independent of the JSON payload; the device cookie is sent by the browser.
function headers(body) {
  const result = {};
  const localId = getLocalId();

  if (body !== undefined) result["Content-Type"] = "application/json";
  if (localId) result["X-Argus-Local-ID"] = localId;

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

// Browser identification starts once per page load, as soon as this module is
// imported. It never rejects, so waiting for it cannot block other requests.
const ready = initIdentifiers(request);

// POSTs to the backend after browser identification has completed, so every
// request carries up-to-date identifiers.
export async function post(path, body) {
  await ready;
  return request(path, body);
}

// GETs from the backend after browser identification has completed.
export async function get(path) {
  await ready;
  return request(path, undefined, "GET");
}

// Turns a failed response into a message suitable for the user.
export function errorMessage({ status, data }) {
  if (status === 0) return "Unable to reach the server. Please try again later.";
  if (status === 400) return "Please check the information you entered and try again.";
  if (status === 429) return "Too many attempts. Please wait a moment and try again.";
  if (status >= 500) return "Something went wrong. Please try again later.";
  return data.error || "Something went wrong. Please try again.";
}
