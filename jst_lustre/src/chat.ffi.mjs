import { ensureVisitor } from "./visitor.ffi.mjs";

// Transport only. Lustre owns rendering and the room model.
const api = "/api/chat/";
let current;

// Every tab render can include a full history window. Share the formatter.
const time = new Intl.DateTimeFormat(undefined, { hour: "2-digit", minute: "2-digit" });
export function clock(ms) {
  return time.format(ms);
}

async function post(path, body) {
  const response = await fetch(api + path, {
    method: "POST", headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body), signal: AbortSignal.timeout(10000),
  });
  if (!response.ok) throw response;
  if (response.status !== 204) return response.json();
}

export function leave() {
  const old = current;
  current = undefined;
  if (!old) return;
  for (const timer of [old.retry, old.idle, old.guard, old.ack]) clearTimeout(timer);
  old.socket?.close();
}

export function connect(id, receive, created) {
  leave();
  const view = current = { id, receive, created, after: "", delay: 500, lastPulse: 0 };
  const retry = () => {
    if (view !== current) return;
    clearTimeout(view.guard);
    clearTimeout(view.ack);
    receive('{"kind":"offline"}');
    view.retry = setTimeout(open, view.delay);
    view.delay = Math.min(8000, view.delay * 2);
  };
  async function open() {
    if (view !== current) return;
    try {
      await ensureVisitor(post);
      if (view !== current) return;
      const url = new URL(api + "live", location.href);
      url.protocol = location.protocol === "https:" ? "wss:" : "ws:";
      if (id) url.searchParams.set("room", id);
      if (view.after) url.searchParams.set("after", view.after);
      const socket = view.socket = new WebSocket(url);
      const guard = () => {
        clearTimeout(view.guard);
        view.guard = setTimeout(() => socket.close(), 45000);
      };
      guard();
      socket.onclose = retry;
      socket.onmessage = ({ data }) => {
        if (view !== current || socket !== view.socket) return;
        guard();
        const f = JSON.parse(data);
        if (f.kind === "ping" && !id) return;
        if (f.kind === "denied") leave();
        if (f.kind === "ready") view.delay = 500;
        if (f.kind === "typing") {
          clearTimeout(view.idle);
          view.idle = setTimeout(() => receive('{"kind":"idle"}'), 3000);
        }
        if (f.kind === "ack" || f.kind === "error") {
          clearTimeout(view.ack);
          if (f.kind === "ack") view.pending = undefined;
        }
        if (f.reset) view.after = "";
        if (f.messages?.length) view.after = f.messages.at(-1).seq;
        receive(data);
      };
    } catch (error) {
      if (view !== current) return;
      if ([401, 403, 404, 405].includes(error.status)) {
        leave();
        receive('{"kind":"denied"}');
      } else retry();
    }
  }
  open();
}

export function command(kind, text) {
  const view = current;
  if (!view) return;
  if (kind === "typing") {
    if (Date.now() - view.lastPulse >= 1200 && view.socket?.readyState === WebSocket.OPEN) {
      view.lastPulse = Date.now();
      view.socket.send(JSON.stringify({ kind }));
    }
    return;
  }
  // An uncertain send can be retried with its original deduplication key.
  if (view.pending?.text !== text || view.pending?.kind !== kind) {
    view.pending = { kind, id: crypto.randomUUID(), text };
  }
  const { id } = view.pending;
  if (kind === "request") {
    post("request", { id, name: text }).then(data => {
      if (view === current) view.created(data.room_id, data.notified);
    }).catch(() => {
      if (view === current) view.receive('{"kind":"error","error":"Could not request a chat. Please try again."}');
    });
    return;
  }
  if (view.socket?.readyState !== WebSocket.OPEN) return view.receive('{"kind":"offline"}');
  view.socket.send(JSON.stringify(view.pending));
  clearTimeout(view.ack);
  view.ack = setTimeout(() => view.socket.close(), 10000);
}
