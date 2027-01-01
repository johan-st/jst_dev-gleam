import { observeThread } from "./chat_viewport.ffi.mjs";
import { ensureVisitor } from "./visitor.ffi.mjs";
import { report } from "./diagnostics.ffi.mjs";

// Transport only. Lustre owns rendering and the room model.
const api = "/api/chat/";
const connections = new Map();
const channel = id => id ? "room" : "inbox";
const day = new Intl.DateTimeFormat(undefined, { month:"short", day:"numeric" });
export const date = ms => day.format(ms);

// Every tab render can include a full history window. Share the formatter.
const time = new Intl.DateTimeFormat(undefined, { hour: "2-digit", minute: "2-digit" });
export function clock(ms) {
  return time.format(ms);
}

async function post(path, body, attempt) {
  const headers = { "Content-Type": "application/json" };
  if (attempt) headers["X-Jst-Attempt"] = attempt;
  const response = await fetch(api + path, {
    method: "POST", headers,
    body: JSON.stringify(body), signal: AbortSignal.timeout(10000),
  });
  if (!response.ok) throw response;
  if (response.status !== 204) return response.json();
}

// Drafts stay in this tab and require a matching authorized room identity.
const prefix = "jst.chat.draft.";
function removeDraft(id) {
  try { sessionStorage.removeItem(prefix + id); } catch { /* Optional storage. */ }
}

export function clearDrafts() {
  try {
    for (const key of Object.keys(sessionStorage)) {
      if (key.startsWith(prefix)) sessionStorage.removeItem(key);
    }
  } catch { /* The in-memory model still works. */ }
}

export function saveDraft(id, text, target) {
  const view = connections.get("room");
  if (view?.id !== id || !view.scope) return;
  if ((!text && !target) || text.length > 16384) return removeDraft(id);
  try {
    sessionStorage.setItem(prefix + id, JSON.stringify({scope:view.scope, text, target}));
  } catch { removeDraft(id); }
}

function restoreDraft(view, frame) {
  const scope = frame.rooms[0].draft_scope;
  if (!scope) return;
  view.scope = scope;
  try {
    const draft = JSON.parse(sessionStorage.getItem(prefix + view.id));
    if (draft?.scope !== scope) return removeDraft(view.id);
    if (typeof draft.text === "string" && typeof draft.target === "string" && /^\d*$/.test(draft.target)) {
      frame.saved_text = draft.text;
      frame.saved_target = draft.target;
    }
  } catch { removeDraft(view.id); }
}

export function leave(id) {
  const old = connections.get(channel(id));
  connections.delete(channel(id));
  if (!old) return;
  for (const timer of [old.retry, ...old.typers.values(), old.guard, ...old.timers.values()]) clearTimeout(timer);
  clearInterval(old.pulse);
  cancelAnimationFrame(old.focusFrame);
  clearTimeout(old.presence);
  old.controller.abort();
  old.socket?.close();
}

export function leaveChat(id, done) {
  post(encodeURIComponent(id) + "/leave", {}).then(() => { removeDraft(id); done(true); }, () => done(false));
}

export function connect(id, token, receive, created) {
  leave(id);
  const view = { id, receive, created, after: "", delay: 500, lastPulse: 0, timers: new Map(), typers: new Map(), controller: new AbortController() };
  const attempt = crypto.randomUUID();
  const start = performance.now();
  let retries = 0;
  connections.set(channel(id), view);
  const active = () => connections.get(channel(id)) === view;
  if (id) view.viewport = observeThread(view);
  const pulse = () => {
    if (!active() || !view.joined || view.socket?.readyState !== WebSocket.OPEN) return;
    const text = document.hidden || !document.hasFocus() ? "away" : "online";
    view.socket.send(JSON.stringify({kind:"presence",text}));
  };
  if (id && !id.startsWith("game-")) {
    view.pulse = setInterval(pulse, 10000);
    for (const event of ["focus", "blur", "visibilitychange"]) {
      window.addEventListener(event, pulse, {signal:view.controller.signal});
    }
  }
  const retry = () => {
    if (!active()) return;
    retries++;
    view.joined = false;
    clearTimeout(view.presence);
    clearTimeout(view.guard);
    for (const timer of view.timers.values()) clearTimeout(timer);
    view.timers.clear();
    for (const timer of view.typers.values()) clearTimeout(timer);
    view.typers.clear();
    receive('{"kind":"offline"}');
    view.retry = setTimeout(open, view.delay);
    view.delay = Math.min(8000, view.delay * 2);
  };
  async function open() {
    if (!active()) return;
    try {
      await ensureVisitor(post, attempt, "chat");
      if (!active()) return;
      if (token) {
        if (document.hidden) {
          document.addEventListener("visibilitychange", open, {once:true,signal:view.controller.signal});
          return;
        }
        await post(encodeURIComponent(id) + "/join", {token}, attempt);
        if (!active()) return;
        token = "";
        history.replaceState(history.state, "", location.pathname + location.search);
      }
      const url = new URL(api + "live", location.href);
      url.searchParams.set("attempt", attempt);
      url.protocol = location.protocol === "https:" ? "wss:" : "ws:";
      if (id) url.searchParams.set("room", id);
      if (view.limit) url.searchParams.set("limit", view.limit);
      if (view.after) url.searchParams.set("after", view.after);
      const socket = view.socket = new WebSocket(url);
      let reason = "chat_socket_closed";
      view.timeout = event => {
        reason = event;
        socket.close();
      };
      const guard = () => {
        clearTimeout(view.guard);
        view.guard = setTimeout(() => view.timeout("chat_socket_timeout"), 45000);
      };
      guard();
      socket.onclose = () => {
        if (!active() || socket !== view.socket) return;
        report(reason, attempt, start, retries, channel(id));
        retry();
      };
      socket.onmessage = ({ data }) => {
        if (!active() || socket !== view.socket) return;
        guard();
        const f = JSON.parse(data);
        if (f.kind === "ping" && !id) return;
        if (f.kind === "remove") removeDraft(f.id);
        if (f.kind === "denied") {
          removeDraft(id);
          leave(id);
        }
        if (f.kind === "ready") {
          view.delay = 500;
          retries = 0;
        }
        if (f.kind === "online" || f.kind === "away") {
          view.lastSeen = time.format(Date.now());
          clearTimeout(view.presence);
          view.presence = setTimeout(() => receive(JSON.stringify({kind:"absent", time:view.lastSeen})), 25000);
        }
        if (f.kind === "typing") {
          const actor = f.actor ?? "";
          clearTimeout(view.typers.get(actor));
          view.typers.set(actor, setTimeout(() => {
            view.typers.delete(actor);
            if (active()) receive(JSON.stringify({kind:"idle", actor}));
          }, 3000));
        }
        if (f.kind === "ack" || f.kind === "history" || f.kind === "error") {
          clearTimeout(view.timers.get(f.id));
          view.timers.delete(f.id);
        }
        if (f.limit) view.limit = f.limit;
        if (f.reset) view.after = "";
        if (f.messages?.length) view.after = f.messages.at(-1).seq;
        if (id && f.kind === "ready" && f.rooms?.length) {
          restoreDraft(view, f);
          if (f.saved_text !== undefined) data = JSON.stringify(f);
        }
        receive(data);
        if (view.older && view.older.id === f.id && (f.kind === "ack" || f.kind === "error")) {
          if (f.kind === "ack") view.viewport.jump(view.older.target);
          view.older = undefined;
        }
        if (id && f.rooms?.length) {
          const joined = view.joined;
          view.joined = !id.startsWith("game-") && f.rooms[0].status === "open" && (f.rooms[0].participants?.length ?? 2) === 2;
          if (view.joined && !joined) {
            pulse();
            clearTimeout(view.presence);
            view.presence = setTimeout(() => receive(JSON.stringify({kind:"absent", time:view.lastSeen})), 13000);
          }
          if (!view.joined) {
            clearTimeout(view.presence);
            view.lastSeen = undefined;
          }
          view.viewport.update(f.rooms[0], f.more);
        }
      };
    } catch (error) {
      if (!active()) return;
      if ([400, 401, 403, 404, 405].includes(error.status)) {
        removeDraft(id);
        leave(id);
        receive('{"kind":"denied"}');
      } else {
        if (error.message !== "session busy") report("chat_admission_failed", attempt, start, retries, channel(id));
        retry();
      }
    }
  }
  open();
}

export const messageID = () => crypto.randomUUID();

export function jump(seq) {
  connections.get("room")?.viewport.jump(seq);
}

export function command(kind, text, id, target) {
  const inbox = ["request", "members", "threads", "accept", "decline"].includes(kind);
  const view = connections.get(inbox ? "inbox" : "room");
  if (!view) return;
  if (kind === "typing") {
    if (Date.now() - view.lastPulse >= 1200 && view.socket?.readyState === WebSocket.OPEN) {
      view.lastPulse = Date.now();
      view.socket.send(JSON.stringify({ kind }));
    }
    return;
  }
  if ((inbox && kind !== "request") || ["room-members", "invite", "retry-notification"].includes(kind)) {
    const active = () => connections.get(inbox ? "inbox" : "room") === view;
    const run = async () => {
      if (kind === "members" || kind === "room-members") {
        const query = inbox ? "" : "?room=" + encodeURIComponent(view.id);
        const response = await fetch(api + "members" + query, {signal:AbortSignal.timeout(10000)});
        if (!response.ok) throw response;
        const members = await response.json();
        if (active()) view.receive(JSON.stringify({kind:"members",id,members}));
      } else if (!inbox) {
        const payload = kind === "invite" ? {id, keys:JSON.parse(text)} : {id};
        await post(encodeURIComponent(view.id) + "/" + kind, payload);
        if (active()) view.receive(JSON.stringify({kind:"ack", id}));
      } else if (kind === "threads") {
        const data = await post("threads", {id, keys:JSON.parse(text)});
        if (active()) view.created(data.room_id,true,id);
      } else {
        await post(encodeURIComponent(text) + "/" + kind, {});
        if (!active()) return;
        if (kind === "accept") view.created(text,true,id);
        else view.receive(JSON.stringify({kind:"ack",id}));
      }
    };
    run().catch(err => {
      if (!active()) return;
      const error = err.status === 429 ? "Please wait a minute and try again." :
        err.status === 409 ? "This selection changed. Check your invitations or select people again." :
        "Could not update chat. Please try again.";
      view.receive(JSON.stringify({kind:"error",id,error}));
    });
    return;
  }
  if (kind === "request") {
    if (view.request?.name !== text) view.request = { id, name:text };
    post("request", view.request).then(data => {
      view.request = undefined;
      if (connections.get("inbox") === view) view.created(data.room_id, data.notified, id);
    }).catch(err => {
      const error = err.status === 429 ? "Too many chat requests. Try again in a minute." : "Could not request a chat. Please try again.";
      if (connections.get("inbox") === view) view.receive(JSON.stringify({kind:"error",id,error}));
    });
    return;
  }
  if (view.socket?.readyState !== WebSocket.OPEN) return view.receive('{"kind":"offline"}');
  if (kind === "older" && target) view.older = { id, target };
  view.socket.send(JSON.stringify({ kind, text, id, target }));
  view.timers.set(id, setTimeout(() => view.timeout("chat_command_timeout"), 10000));
}

// A second interaction can arrive before Lustre has painted the first.
// Only the newest focus request in the active room may move the keyboard.
function focusAfterRender(room, focus) {
  const view = connections.get("room");
  if (!view || view.id !== room) return;
  cancelAnimationFrame(view.focusFrame);
  view.focusFrame = requestAnimationFrame(() => {
    view.focusFrame = requestAnimationFrame(() => {
      if (connections.get("room") === view) focus();
    });
  });
}

export function focusActions(room, seq, open) {
  focusAfterRender(room, () => {
    const trigger = document.getElementById("message-trigger-" + seq);
    if (!trigger || trigger.getAttribute("aria-expanded") !== String(open)) return;
    if (!open) {
      if (document.activeElement === document.body) trigger.focus({preventScroll:true});
      return;
    }
    const panel = document.getElementById("message-panel-" + seq);
    if (!panel || panel.contains(document.activeElement)) return;
    panel.scrollIntoView({block:"nearest"});
    panel.focus({preventScroll:true});
  });
}

export function focusComposer(room, latest) {
  focusAfterRender(room, () => {
    const thread = document.querySelector('[data-ui="chat-thread"]');
    if (!thread) return;
    const log = thread.querySelector('[role="log"]');
    if (latest && log) log.scrollTop = 0;
    const field = thread.querySelector('[data-ui="attachment-confirmation"], [data-ui="inline-form"] textarea');
    if (field && !field.contains(document.activeElement)) field.focus({preventScroll:true});
  });
}

// Only local JPEG/PNG selections up to the upload limit reach this preview.
// Data URLs live with their model entry and require no object URL registry.
export function inspectImage(file, done) {
  const reader = new FileReader();
  const fail = () => done("", "Could not open this image. Choose a JPEG or PNG.");
  reader.onerror = fail;
  reader.onload = async () => {
    const image = new Image();
    image.src = reader.result;
    try {
      await image.decode();
    } catch {
      return fail();
    }
    if (image.naturalWidth > 4096 || image.naturalHeight > 4096) {
      return done("", "Choose an image up to 4096 × 4096 pixels.");
    }
    done(reader.result, "");
  };
  const type = /\.png$/i.test(file.name) ? "image/png" : "image/jpeg";
  reader.readAsDataURL(file.slice(0, file.size, type));
}

export async function upload(room, id, file, done) {
  const view = connections.get("room");
  if (view?.id !== room) return;
  let error = "Could not send this file. Please retry.";
  try {
    const query = new URLSearchParams({id, name:file.name});
    const response = await fetch(api + encodeURIComponent(room) + "/file?" + query, {
      method:"POST", headers:{"Content-Type":"application/octet-stream"},
      body:file, signal:AbortSignal.any([view.controller.signal,AbortSignal.timeout(15000)])
    });
    if (response.ok) error = "";
    if (response.status === 400) error = "Use a JPEG, PNG, PDF or text file. Images must fit within 4096 × 4096.";
    if (response.status === 429) error = "Wait 30 seconds before sending another file.";
  } catch { /* Leave the selection available for retry. */ }
  if (connections.get("room") === view) done(error);
}
