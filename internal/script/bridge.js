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
  // post sends m to Go. It returns an error text when m could not be sent,
  // and nothing when it was. An engine whose native function answers with a
  // promise may still fail later; onFail gets that.
  const post = (m, onFail = (why) => console.error("go-webview: " + why)) => {
    let text;
    try {
      text = JSON.stringify({ ...m, key });
    } catch (e) {
      // A result JSON cannot hold (a DOM node, a cycle) ends here; tell Go.
      if (m.op === "evalResult" && m.err === undefined) {
        return post({ op: "evalResult", id: m.id, err: "result is not JSON: " + e });
      }
      return "not JSON: " + e;
    }
    // Looked up on each post, not once: an engine may define it after this
    // script runs (glaze on macOS injects its bindings after Init scripts).
    const nativePost = window["%POST%"];
    if (typeof nativePost !== "function") {
      console.error("go-webview: the native bridge is missing");
      return "the native bridge is missing";
    }
    try {
      const sent = nativePost(text);
      if (sent && typeof sent.then === "function") sent.then(undefined, (e) => onFail(String(e)));
    } catch (e) {
      return String(e);
    }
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
        const fail = (why) => {
          if (!pending.delete(id)) return; // answered after all
          reject(new Error("go-webview: call not sent: " + why));
        };
        const failed = post({ op: "call", id, name, data: args === undefined ? null : args }, fail);
        if (failed) fail(failed);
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
        if (!loaded) return later(() => this.emit(name, payload));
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
      async eval(id, js, doc) {
        // Meant for an earlier document: Go asked before the page changed.
        if (doc !== page) return post({ op: "evalResult", id, changed: true });
        if (!loaded) return later(() => this.eval(id, js, doc), id);
        try {
          const v = await (0, eval)(js);
          post({ op: "evalResult", id, data: v === undefined ? null : v });
        } catch (e) {
          post({ op: "evalResult", id, err: String((e && e.message) || e) });
        }
      },
    }),
  });

  // Emit and eval wait until the page's own scripts have run and registered
  // their listeners. ready tells Go which document this is, so Go can hold
  // its scripts across a page change and end evals the old page never
  // answered.
  let loaded = false;
  const early = [];
  // later queues run until the page is loaded. The queue is capped, like
  // Go's: an eval that does not fit is answered, an emit is dropped.
  const later = (run, evalID) => {
    if (early.length < 1024) return void early.push(run);
    if (evalID) post({ op: "evalResult", id: evalID, err: "go-webview: too many scripts wait for the page" });
    else console.warn("go-webview: too many events wait for the page; one dropped");
  };
  const ready = () => {
    loaded = true;
    post({ op: "ready", doc: page, url: location.href });
    for (const run of early.splice(0)) run();
  };
  // gone tells Go this page is leaving, so Go knows no app:// page is
  // shown until the next ready. A page restored from the back/forward
  // cache comes back with the same document id.
  addEventListener("pagehide", () => {
    if (loaded) post({ op: "gone", doc: page });
  });
  addEventListener("pageshow", (event) => {
    if (event.persisted) post({ op: "ready", doc: page, url: location.href });
  });
  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", ready, { once: true });
  } else {
    ready();
  }
})();
