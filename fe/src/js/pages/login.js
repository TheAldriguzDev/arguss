import { post, errorMessage } from "../api.js";

const form = document.querySelector("#login-form");
const error = document.querySelector("#form-error");
const button = form.querySelector("button");

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  error.textContent = "";
  button.disabled = true;

  const res = await post("/auth/login", {
    email: form.email.value.trim(),
    password: form.password.value,
  });

  if (res.ok) {
    window.location.href = "/honey";
    return;
  }

  error.textContent = errorMessage(res);
  button.disabled = false;
});
