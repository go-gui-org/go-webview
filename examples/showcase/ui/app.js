// Shared by both pages: tell Go which page this is, follow the colour mode
// Go sets, show Go's messages as toasts, and send the contact form to Go.
// Loaded at the end of <body>, so the listeners exist before go-webview
// starts delivering Go's events at DOMContentLoaded.
(() => {
  const page = document.body.dataset.page;

  const setTheme = (mode) => {
    document.documentElement.setAttribute("data-bs-theme", mode);
    try {
      sessionStorage.setItem("theme", mode);
    } catch {
      // Storage may be off for this scheme; the page still switches.
    }
  };

  const toastArea = document.getElementById("toasts");
  window.showToast = (title, text, kind = "primary") => {
    const el = document.createElement("div");
    el.className = "toast";
    el.setAttribute("role", "status");
    el.innerHTML = `
      <div class="toast-header">
        <i class="bi bi-chat-square-dots-fill text-${kind} me-2"></i>
        <strong class="me-auto"></strong>
        <button type="button" class="btn-close" data-bs-dismiss="toast" aria-label="Close"></button>
      </div>
      <div class="toast-body"></div>`;
    el.querySelector("strong").textContent = title;
    el.querySelector(".toast-body").textContent = text;
    toastArea.append(el);
    // Bootstrap keeps every instance in its own registry until dispose.
    el.addEventListener("hidden.bs.toast", () => {
      bootstrap.Toast.getInstance(el)?.dispose();
      el.remove();
    });
    bootstrap.Toast.getOrCreateInstance(el, { delay: 5000 }).show();
  };

  if (!window.gogui) {
    // Opened in a plain browser, or after leaving app://.
    console.warn("go-webview bridge not available");
    return;
  }

  gogui.on("theme", setTheme);
  gogui.on("toast", (text) => showToast("From go-gui", text));
  gogui
    .call("page", page)
    .then((answer) => setTheme(answer.theme))
    .catch((err) => showToast("Bridge", err.message, "danger"));

  // The contact form, on the landing page only.
  const form = document.getElementById("contact");
  if (form) {
    form.addEventListener("submit", async (event) => {
      event.preventDefault();
      const data = Object.fromEntries(new FormData(form));
      const button = form.querySelector("button[type=submit]");
      button.disabled = true;
      try {
        const reply = await gogui.call("contact", data);
        showToast("go-gui", reply, "success");
        form.reset();
      } catch (err) {
        showToast("go-gui refused", err.message, "danger");
      } finally {
        button.disabled = false;
      }
    });
  }
})();
