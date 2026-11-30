import { post, errorMessage } from "../api.js";
import { ready, getLocalId } from "../signals/storage.js";

const form = document.querySelector("#login-form");
const error = document.querySelector("#form-error");
const button = form.querySelector("button");

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  error.textContent = "";
  button.disabled = true;

  // Make sure both browser identifiers are initialized before logging in.
  await ready;

  const res = await post("/auth/login", {
    email: form.email.value.trim(),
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
