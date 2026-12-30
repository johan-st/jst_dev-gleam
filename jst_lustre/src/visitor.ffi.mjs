// Migrate the two path-scoped legacy cookies in order, even across tabs.
// The server alone issues and reads the HttpOnly guest identity.
export function ensureVisitor(post) {
  const request = () => post("session", {});
  return navigator.locks ? navigator.locks.request("jst.guest", request) : request();
}
