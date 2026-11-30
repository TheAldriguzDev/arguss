import { post, errorMessage } from "../api.js";
import { ready, getLocalId } from "../signals/storage.js";

const form = document.querySelector("#signup-form");
const error = document.querySelector("#form-error");
const button = form.querySelector("button");

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  error.textContent = "";

  // The backend hashes passwords with bcrypt, which accepts at most 72 bytes.
  if (new TextEncoder().encode(form.password.value).length > 72) {
    error.textContent = "Password is too long.";
    return;
  }

  button.disabled = true;

  // Make sure both browser identifiers are initialized before signing up.
  await ready;

  const res = await post("/auth/signup", {
    firstName: form.firstName.value.trim(),
    middleNames: form.middleNames.value.trim(),
    lastName: form.lastName.value.trim(),
    email: form.email.value.trim(),
    phoneNumber: form.phoneNumber.value.trim(),
    password: form.password.value,
    localStorageId: getLocalId(),
  });

  if (res.ok) {
    window.location.href = "/honey";
    return;
  }

  error.textContent = errorMessage(res);
  button.disabled = false;
});
