// Small helper for calling the Argus backend.

export const API_URL = "http://localhost:3000";

// POSTs JSON to the backend, sending and receiving the session cookie.
// Returns { ok, status, data }; status is 0 when the server is unreachable.
export async function post(path, body = {}) {
  try {
    const res = await fetch(API_URL + path, {
      method: "POST",
      credentials: "include",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    });
    const data = await res.json().catch(() => ({}));
    return { ok: res.ok, status: res.status, data };
  } catch {
    return { ok: false, status: 0, data: {} };
  }
}

// Turns a failed response into a message suitable for the user.
export function errorMessage({ status, data }) {
  if (status === 0) return "Unable to reach the server. Please try again later.";
  if (status === 400) return "Please check the information you entered and try again.";
  if (status === 429) return "Too many attempts. Please wait a moment and try again.";
  if (status >= 500) return "Something went wrong. Please try again later.";
  return data.error || "Something went wrong. Please try again.";
}
