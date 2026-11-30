// Manage persistent identifiers.
//
// Both identifiers are generated and validated by the backend (/browser/init):
// - argus-device-id: HttpOnly cookie, set by the backend, never read here.
// - argus-local-id: kept in local storage, sent in the X-Argus-Local-ID header.
//
// This module has no imports: api.js depends on it, so importing api.js here
// would create a circular dependency.

const KEY = "argus-local-id";

// Local storage may be unavailable (disabled, blocked or full) and then throws.
// In that case the identifier is simply treated as missing.
export function getLocalId() {
  try {
    return localStorage.getItem(KEY);
  } catch {
    return null;
  }
}

function setLocalId(id) {
  try {
    localStorage.setItem(KEY, id);
  } catch {
    // Storage unavailable: nothing to persist.
  }
}

// Asks the backend to validate or issue both identifiers and stores the local
// one. `request` is the raw API call provided by api.js. Never throws: a
// failure only means the identifiers are not refreshed.
export async function initIdentifiers(request) {
  const res = await request("/browser/init");

  if (res.ok && res.data.localStorageId) {
    setLocalId(res.data.localStorageId);
  }
}
