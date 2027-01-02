import { ensureVisitor } from "../visitor.ffi.mjs";
import { report } from "../diagnostics.ffi.mjs";

// The browser owns one room connection. Changing pages invalidates callbacks
// from the previous socket, including any reconnect timer or pending request.
const api = "/api/games/hnefatafl/";
let current;

export const newAttempt = () => crypto.randomUUID();

async function post(path, body = {}, attempt = "") {
  const headers = { "Content-Type": "application/json" };
  if (attempt) headers["X-Jst-Attempt"] = attempt;
  const response = await fetch(api + path, {
    method: "POST",
    headers,
    body: JSON.stringify(body),
    signal: AbortSignal.timeout(9000),
  });
  if (response.status === 204) return;
  if (!response.ok) {
    const data = await response.json().catch(() => ({}));
    throw Object.assign(new Error(data?.error || "request failed"), { status: response.status });
  }
  return response.json();
}

export function leave() {
  const previous = current;
  current = undefined;
  previous?.socket?.close();
  clearTimeout(previous?.timer);
  clearTimeout(previous?.watchdog);
  clearTimeout(previous?.confirmation);
  clearTimeout(previous?.copyTimer);
}

let picker;
export function stop_members() {
  picker?.close();
  picker = undefined;
}

export function members(receive) {
  stop_members();
  const source = picker = new EventSource(api + "members/live");
  source.onmessage = event => {
    if (picker === source) receive(event.data);
  };
  source.addEventListener("denied", () => {
    source.close();
    if (picker === source) receive("");
  });
  source.onerror = () => {
    if (picker === source) {
      report("member_feed_failed");
      receive("");
    }
  };
}

export function create(body, created, failed) {
  const request = { attempt: newAttempt() };
  current = request;
  ensureSession(request.attempt).then(() => request === current ? post("create", body, request.attempt) : null).then(result => {
    if (request === current && result) created(result.id, result.notified !== false);
  }).catch(error => {
    if (request !== current) return;
    if (error.message === "session busy") return failed("Another tab is setting up your session. Wait a moment and try again.");
    if (error.message === "invalid invitation") return failed(error.message);
    if (error.message === "rate limited") return failed("Please wait a minute before starting another game.");
    failed(error.message === "access denied"
      ? "Your role cannot create games."
      : "Could not start a game. Check your connection and try again.");
  });
}

export function connect(id, round, acceptedAttempt, receive, delivered, status) {
  leave();
  const room = { id, delay: 500, attempt: acceptedAttempt || newAttempt(),
    start: performance.now(), retries: 0, source: acceptedAttempt ? "member" : "direct" };
  current = room;
  if (!/^[A-Z2-7]{8}$/.test(id)) return status("Invalid room code.");
  const retry = (reason = "offline") => {
    if (room !== current) return;
    room.retries++;
    status(reason);
    room.timer = setTimeout(open, room.delay);
    room.delay = Math.min(8000, room.delay * 2);
  };
  const open = async () => {
    if (current !== room) return;
    try {
      const params = new URLSearchParams(location.hash.slice(1));
      const kind = params.has("join") || params.has("challenge") ? "join" : params.has("watch") ? "watch" : "";
      if (kind) room.source = kind === "join" ? "link" : "watch";
      // An accepted member seat belongs to the account. Its live endpoint
      // checks that account directly, even if another tab is migrating a guest.
      if (!acceptedAttempt || kind) await ensureSession(room.attempt);
      if (current !== room) return;
      if (kind) {
        await post(id + "/" + kind, { token: params.get("challenge") ?? params.get(kind) }, room.attempt);
        if (current !== room) return;
        history.replaceState(history.state, "", location.pathname + location.search);
      }
    } catch (e) {
      if (current !== room) return;
      if (e.message === "session busy") return retry("session busy");
      const message = {
        "already host": "You already host this game. Send the player link to your opponent.",
        "seat taken": "Another player has already joined this game.",
        "private game": "This invitation is invalid. Ask the host for a new link.",
        "access denied": "Your role cannot use this game invitation.",
        "room closed": "This game has been closed.",
      }[e.message];
      if (message) return status(message);
      report("game_admission_failed", room.attempt, room.start, room.retries, room.source);
      return retry();
    }
    const url = new URL(api + id + "/live", location.href);
    url.searchParams.set("attempt", room.attempt);
    if (round > 0) url.searchParams.set("round", round);
    url.protocol = location.protocol === "https:" ? "wss:" : "ws:";
    let socket;
    try {
      socket = room.socket = new WebSocket(url);
    } catch {
      report("game_socket_failed", room.attempt, room.start, room.retries, room.source);
      return retry();
    }
    let received = false;
    const disconnected = (code, event) => {
      if (room !== current || socket !== room.socket) return;
      room.socket = undefined;
      clearTimeout(room.watchdog);
      clearTimeout(room.confirmation);
      room.move = undefined;
      report(event, room.attempt, room.start, room.retries, room.source);
      if (code === 1008) return status("session changed");
      retry();
    };
    const monitor = (timeout) => {
      clearTimeout(room.watchdog);
      room.watchdog = setTimeout(() => {
        disconnected(0, "game_socket_timeout");
        socket.close();
      }, timeout);
    };
    monitor(10000);
    socket.onmessage = ({ data }) => {
      if (current !== room || room.socket !== socket) return;
      let state;
      try {
        state = JSON.parse(data);
        if (!state?.error && !state?.unchanged && !state?.delivered && !state?.history?.length) {
          throw new Error("invalid frame");
        }
      } catch {
        disconnected(0, "game_decode_failed");
        socket.close();
        return;
      }
      const { unchanged, error } = state;
      if (received || (!unchanged && !state.delivered && !error)) monitor(45000);
      if (state.delivered) return delivered(state.round, state.ply);
      if (unchanged) return;
      if (error) {
        leave();
        if (round > 0 && error === "invalid round") return status(error);
        return status(error === "room closed" ? "closed" : "private");
      }
      received = true;
      if (room.move && (room.move.round !== state.round ||
          state.history.length - 1 > room.move.expected_move)) {
        clearTimeout(room.confirmation);
        room.move = undefined;
      }
      room.delay = 500;
      receive(data);
    };
    socket.onclose = ({ code }) => disconnected(code, "game_socket_closed");
  };
  open();
}

// Only report readiness after the Lustre decoder has accepted a full board.
export function boardDecoded(id, ok) {
  const room = current;
  if (room?.id !== id) return;
  if (!ok) {
    report("game_decode_failed", room.attempt, room.start, room.retries, room.source);
    room.socket?.close();
  } else if (!room.decoded || room.retries) {
    report("game_ready", room.attempt, room.start, room.retries, room.source);
    room.decoded = true;
    room.retries = 0;
  }
}

export function acknowledge(id, round, ply) {
  const socket = current?.socket;
  if (current?.id === id && socket?.readyState === WebSocket.OPEN) {
    socket.send(JSON.stringify({ round, ply }));
  }
}

// Coalesce overlapping room requests while establishing a guest cookie.
let opening;
function ensureSession(attempt) {
  return opening ??= ensureVisitor(post, attempt, "game").finally(() => { opening = undefined; });
}

let directory;
export function stop_mine() {
  const previous = directory;
  directory = undefined;
  clearTimeout(previous?.timer);
  previous?.socket?.close();
}

export function mine(attempt, receive, offline, changed) {
  stop_mine();
  const stream = { delay: 500, start: performance.now(), retries: 0, attempt: attempt || newAttempt() };
  directory = stream;
  const retry = () => {
    if (directory !== stream) return;
    report("game_directory_offline", stream.attempt, stream.start, stream.retries++);
    offline();
    stream.timer = setTimeout(open, stream.delay);
    stream.delay = Math.min(8000, stream.delay * 2);
  };
  const open = () => {
    try {
      if (directory !== stream) return;
      const url = new URL(api + "mine", location.href);
      url.searchParams.set("attempt", stream.attempt);
      url.protocol = location.protocol === "https:" ? "wss:" : "ws:";
      const socket = stream.socket = new WebSocket(url);
      socket.onmessage = ({ data }) => {
        if (directory !== stream) return;
        stream.delay = 500;
        stream.retries = 0;
        receive(data);
      };
      socket.onclose = ({ code }) => {
        if (directory !== stream) return;
        if (code === 1008) return changed();
        retry();
      };
    } catch { retry(); }
  };
  open();
}

async function reservation(path, data, done, attempt, accepting) {
  const start = performance.now();
  try {
    await post(path, data, attempt);
  } catch (e) {
    if (accepting && (!e.status || e.status >= 500)) {
      report("accept_unconfirmed", attempt, start, 0, "member");
      return done("unconfirmed");
    }
    return done({
      "invalid invitation": e.message,
      "access denied": "Your role does not allow this action.",
      "invitation unavailable": "This invitation is no longer available.",
      "private game": "This invitation is no longer available.",
      "seat taken": "The seat is already reserved or taken.",
      "room closed": "This game has been closed.",
    }[e.message] ?? "Could not update the invitation. Check your connection and try again.");
  }
  done("");
}

export function invite(id, username, member_key, invite_version, done) {
  const room = current;
  if (room?.id !== id) return;
  reservation(id + (invite_version ? "/withdraw" : "/invite"), { username, member_key, invite_version },
    error => { if (room === current) done(error); }, room.attempt);
}

export function answer(id, invite_version, accept, attempt, done) {
  reservation(id + (accept ? "/accept" : "/decline"), { invite_version }, done, attempt, accept);
}

function command(path, body, failed, message) {
  const room = current;
  post(path, body, room?.attempt).catch(() => {
    if (current !== room) return;
    failed(message);
    room?.socket?.close();
  });
}

export function move(id, round, from, to, expected_move, failed) {
  const room = current;
  if (room?.id !== id) return;
  const start = performance.now();
  const move = room.move = { round, from, to, expected_move, command_id: crypto.randomUUID() };
  // The socket may win the race with HTTP. A late timeout must never roll
  // back a confirmed position or disconnect a later turn.
  const resync = () => {
    if (room !== current || room.move !== move) return;
    report("game_move_unconfirmed", room.attempt, start, room.retries, room.source);
    failed("Move not confirmed. Checking the latest board…");
    room.socket.close();
  };
  post(id + "/move", move, room.attempt).then(() => {
    if (room === current && room.move === move) {
      room.confirmation = setTimeout(resync, 2500);
    }
  }).catch(resync);
}

export async function computer_command(id, kind, body, done) {
  const room = current;
  if (room?.id !== id) return;
  try {
    await post(id + "/" + kind, body, room.attempt);
    if (room === current) done("");
  } catch (error) {
    if (room !== current) return;
    done({
      "invalid computer settings": "Check the computer limits and try again.",
      "invalid branch": "Choose a position before the game ended.",
      "stale settings": "Settings changed in another tab. Check them and try again.",
      "stale round": "The live round changed. Check the game log and try again.",
      "private game": "Only the player can change the computer game.",
    }[error.message] ?? "Couldn’t confirm the change. Check the game and try again.");
  }
}

export function rematch(id, round, rematch_version, action, failed) {
  command(id + "/rematch", { round, rematch_version, action },
    failed, "Rematch changed. Checking the latest game…");
}

export function link(kind, token) {
  return location.origin + location.pathname + "#" + kind + "=" + token;
}

export async function copy_link(kind, token, copied) {
  const room = current;
  const url = link(kind, token);
  try {
    await navigator.clipboard.writeText(url);
    if (room !== current) return;
    copied(kind);
    clearTimeout(room.copyTimer);
    room.copyTimer = setTimeout(() => {
      if (room === current) copied("");
    }, 2200);
  } catch {
    window.prompt("Copy this private link", url);
  }
}
