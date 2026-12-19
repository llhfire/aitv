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

const authCard = document.querySelector(".login-card");
const authTabs = Array.from(document.querySelectorAll("[data-auth-tab]"));
const authPanels = Array.from(document.querySelectorAll("[data-auth-panel]"));
function selectAuthTab(name) {
  for (const tab of authTabs) {
    const active = tab.dataset.authTab === name;
    tab.setAttribute("aria-selected", String(active));
    tab.tabIndex = active ? 0 : -1;
  }
  for (const panel of authPanels) {
    panel.hidden = panel.dataset.authPanel !== name;
  }
}
if (authTabs.length > 0) {
  authTabs.forEach((tab, index) => {
    tab.addEventListener("click", () => selectAuthTab(tab.dataset.authTab));
    tab.addEventListener("keydown", (event) => {
      if (event.key !== "ArrowRight" && event.key !== "ArrowLeft") return;
      event.preventDefault();
      const step = event.key === "ArrowRight" ? 1 : -1;
      const next = authTabs[(index + step + authTabs.length) % authTabs.length];
      selectAuthTab(next.dataset.authTab);
      next.focus();
    });
  });
  const startTab =
    authCard?.dataset.enterpriseNotice === "true" || window.location.hash === "#enterprise"
      ? "enterprise"
      : authCard?.dataset.registerNotice === "true" || window.location.hash === "#register"
        ? "register"
        : "login";
  selectAuthTab(startTab);
}
const registerForm = document.querySelector("[data-register-form]");
if (registerForm) {
  const radios = Array.from(registerForm.querySelectorAll('input[name="accountType"]'));
  const companyField = registerForm.querySelector("[data-company-field]");
  const companyInput = companyField?.querySelector('input[name="companyName"]');
  const syncAccountType = () => {
    const enterprise = radios.some((radio) => radio.checked && radio.value === "enterprise");
    if (companyField) companyField.hidden = !enterprise;
    if (companyInput) {
      companyInput.required = enterprise;
      if (!enterprise) companyInput.value = "";
    }
  };
  radios.forEach((radio) => radio.addEventListener("change", syncAccountType));
  syncAccountType();
}

const loginMethodTabs = Array.from(document.querySelectorAll("[data-login-method]"));
const loginMethodPanels = Array.from(document.querySelectorAll("[data-login-panel]"));
function selectLoginMethod(name) {
  for (const tab of loginMethodTabs) {
    tab.setAttribute("aria-selected", String(tab.dataset.loginMethod === name));
  }
  for (const panel of loginMethodPanels) {
    panel.hidden = panel.dataset.loginPanel !== name;
  }
}
if (loginMethodTabs.length > 0) {
  loginMethodTabs.forEach((tab) => {
    tab.addEventListener("click", () => {
      if (tab.getAttribute("aria-disabled") === "true") return;
      selectLoginMethod(tab.dataset.loginMethod);
    });
  });
  selectLoginMethod("password");
}
