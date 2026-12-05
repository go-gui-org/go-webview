// The page side of the go-webview bridge. A mode injects it into every page
// before the page's own scripts; it defines window.gogui on app:// pages
// only. %POST% is replaced with the name of the mode's native post
// function, which takes one JSON string, and %KEY% with the window's
// bearer token. Every message carries the token; the mode drops messages
// without it. A remote page or iframe can call the native function too,
// but never gets this far, so it cannot learn the token.
(() => {
  if (location.protocol !== "app:" || window.gogui) return;
  const key = "%KEY%";
  const post = (m) => {
    let text;
    try {
      text = JSON.stringify({ ...m, key });
    } catch (e) {
      // A result JSON cannot hold (a DOM node, a cycle) ends here; tell Go.
      if (m.op === "evalResult" && m.err === undefined) {
        post({ op: "evalResult", id: m.id, err: "result is not JSON: " + e });
      }
      return;
    }
    // Looked up on each post, not once: an engine may define it after this
    // script runs (glaze on macOS injects its bindings after Init scripts).
    const nativePost = window["%POST%"];
    if (typeof nativePost !== "function") {
      console.error("go-webview: the native bridge is missing");
      return;
    }
    nativePost(text);
  };
  const page = Math.random().toString(36).slice(2);
  let next = 0;
  const pending = new Map();
  const listeners = new Map();

  const gogui = Object.freeze({
    // call runs the Go handler registered for name and resolves with its
    // result. A Go error, or a name with no handler, rejects.
    call(name, args) {
      const id = page + "-" + ++next;
      return new Promise((resolve, reject) => {
        pending.set(id, { resolve, reject });
        post({ op: "call", id, name, data: args === undefined ? null : args });
      });
    },
    // on calls fn with each payload Go emits under name. It returns a
    // function that removes fn again.
    on(name, fn) {
      let set = listeners.get(name);
      if (!set) listeners.set(name, (set = new Set()));
      set.add(fn);
      return () => set.delete(fn);
    },
  });
  Object.defineProperty(window, "gogui", { value: gogui });

  // Entry points for the mode. Not for pages.
  Object.defineProperty(window, "__gogui", {
    value: Object.freeze({
      settle(id, err, value) {
        const p = pending.get(id);
        if (!p) return; // a call from a page that has since reloaded
        pending.delete(id);
        if (err === null) p.resolve(value);
        else p.reject(new Error(err));
      },
      emit(name, payload) {
        const set = listeners.get(name);
        if (!set) return;
        for (const fn of [...set]) {
          try {
            fn(payload);
          } catch (e) {
            console.error(e);
          }
        }
      },
      async eval(id, js) {
        try {
          const v = await (0, eval)(js);
          post({ op: "evalResult", id, data: v === undefined ? null : v });
        } catch (e) {
          post({ op: "evalResult", id, err: String((e && e.message) || e) });
        }
      },
    }),
  });

  // Go holds back emit and eval until the page's own scripts have run and
  // registered their listeners.
  const ready = () => post({ op: "ready" });
  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", ready, { once: true });
  } else {
    ready();
  }
})();
