import { report } from "./diagnostics.ffi.mjs";

// Migrate the two path-scoped legacy cookies in order, even across tabs.
// The server alone issues and reads the HttpOnly guest identity.
export async function ensureVisitor(post, attempt, source) {
  const request = () => post("session", {}, attempt);
  // Cancel the queued acquisition itself. A race with an independent timer
  // would leave a stale cookie writer queued behind the other tab.
  const start = performance.now();
  const signal = AbortSignal.timeout(2500);
  let acquired = false;
  try {
    if (!navigator.locks) return await request();
    return await navigator.locks.request("jst.guest", { signal }, () => {
      acquired = true;
      return request();
    });
  } catch (error) {
    if (navigator.locks && !acquired && signal.aborted) {
      report("visitor_lock_timeout", attempt, start, 0, source);
      throw new Error("session busy");
    }
    report("visitor_session_failed", attempt, start, 0, source);
    throw error;
  }
}
