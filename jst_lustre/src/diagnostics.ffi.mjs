// Only fixed codes and bounded measurements cross this boundary. Never send
// the exception, location, user agent, form values or an application's IDs.
const pages = new Set(["games", "chat", "join", "profile", "admin", "article", "articles",
  "url", "push-me", "dashboard", "debug", "about", "ui-components", "djot-demo"]);
let budget = 12;
let refill = 0;

export function report(event, attempt = "", start = performance.now(), retries = 0, source = "", failure = "") {
  try {
    const now = performance.now();
    if (now >= refill) {
      budget = 12;
      refill = now + 60000;
    }
    if (budget <= 0) return;
    budget--;
    const page = location.pathname.split("/")[1];
    const body = {
      event, source, page: pages.has(page) ? page : "site",
      elapsed_ms: Math.min(600000, Math.max(0, Math.round(now - start))),
      retries: Math.min(100, retries), online: navigator.onLine, hidden: document.hidden,
    };
    const headers = { "Content-Type": "application/json" };
    if (failure) body.failure = failure;
    if (attempt) headers["X-Jst-Attempt"] = attempt;
    fetch("/api/diagnostics", {
      method: "POST", headers, body: JSON.stringify(body), keepalive: true,
      referrerPolicy: "no-referrer", credentials: "same-origin",
    }).catch(() => {});
  } catch {
    // Diagnostics must never interfere with a user action.
  }
}

// Choose a family locally. A request path can contain private resource IDs.
export function startRequest(path) {
  const start = performance.now();
  const family = path.split("/")[2];
  const source = ["auth", "article", "users", "url", "notifications"].includes(family) ? family : "site";
  return () => report("http_network_failed", "", start, 0, source);
}

function category(value) {
  if (value instanceof TypeError) return "type";
  if (value instanceof ReferenceError) return "reference";
  if (value instanceof RangeError) return "range";
  if (value instanceof SyntaxError) return "syntax";
  if (value instanceof DOMException) return "dom";
  return "unknown";
}

export function watchErrors() {
  window.addEventListener("error", e => report("script_error", "", 0, 0, "site", category(e.error)));
  window.addEventListener("unhandledrejection", e => report("unhandled_rejection", "", 0, 0, "site", category(e.reason)));
}
