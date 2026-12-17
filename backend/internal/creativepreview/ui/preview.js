for (const button of document.querySelectorAll("[data-secret-target]")) {
  const input = document.getElementById(button.dataset.secretTarget);
  if (!(input instanceof HTMLInputElement)) continue;
  button.hidden = false;
  button.addEventListener("click", () => {
    const visible = button.getAttribute("aria-pressed") !== "true";
    input.type = visible ? "text" : "password";
    button.setAttribute("aria-pressed", String(visible));
    button.textContent = visible ? "隐藏密码" : "显示密码";
  });
}
