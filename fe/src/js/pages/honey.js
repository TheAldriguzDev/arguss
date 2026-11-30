import { post, errorMessage } from "../api.js";

const button = document.querySelector("#logout");
const error = document.querySelector("#page-error");

button.addEventListener("click", async () => {
  error.textContent = "";
  button.disabled = true;

  const res = await post("/auth/logout");

  if (res.ok) {
    window.location.href = "/";
    return;
  }

  error.textContent = errorMessage(res);
  button.disabled = false;
});
