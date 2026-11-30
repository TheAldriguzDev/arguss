// Manage persistent identifiers.
//
// Both identifiers are generated and validated by the backend (/browser/init):
// - argus-device-id: HttpOnly cookie, set by the backend, never read here.
// - argus-local-id: kept in local storage and sent back to the backend.

import { post } from "../api.js";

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

// Sends the current local identifier and stores the one the backend keeps or
// issues. Never throws: a failure only means the identifiers are not refreshed.
async function init() {
  const res = await post("/browser/init", { localStorageId: getLocalId() });

  if (res.ok && res.data.localStorageId) {
    setLocalId(res.data.localStorageId);
  }
}

// Runs once per page load. Signup and login await it before submitting.
export const ready = init();
