// The browser owns one room connection. Changing pages invalidates callbacks
// from the previous socket, including any reconnect timer or pending request.
const api = "/api/games/hnefatafl/";
let current;

async function post(path, body = {}) {
  const response = await fetch(api + path, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
    signal: AbortSignal.timeout(9000),
  });
  if (response.status === 204) return;
  const data = await response.json();
  if (!response.ok) throw new Error(data.error);
  return data;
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

export function create(side, created, failed) {
  const request = {};
  current = request;
  post("session").then(() => post("create", { side })).then(({id}) => {
    if (request === current) created(id);
  }).catch(error => {
    if (request === current) failed(error.message === "access denied"
      ? "Your role cannot create games."
      : "Could not start a game. Check your connection and try again.");
  });
}

export function connect(id, round, receive, delivered, status) {
  leave();
  const room = { id, delay: 500 };
  current = room;
  if (!/^[A-Z2-7]{8}$/.test(id)) return status("Invalid room code.");
  const retry = () => {
    if (room !== current) return;
    status("offline");
    room.timer = setTimeout(open, room.delay);
    room.delay = Math.min(8000, room.delay * 2);
  };
  const open = async () => {
    if (current !== room) return;
    try {
      await post("session");
      if (current !== room) return;
      const params = new URLSearchParams(location.hash.slice(1));
      const kind = params.has("join") ? "join" : params.has("watch") ? "watch" : "";
      if (kind) {
        await post(id + "/" + kind, { token: params.get(kind) });
        if (current !== room) return;
        history.replaceState(history.state, "", location.pathname);
      }
    } catch (e) {
      if (current !== room) return;
      const message = {
        "already host": "This browser already holds the host’s seat. Open the link in a different browser or private window.",
        "seat taken": "Another player has already joined this game.",
        "private game": "This invitation is invalid. Ask the host for a new link.",
        "access denied": "Your role cannot use this game invitation.",
      }[e.message];
      return message ? status(message) : retry();
    }
    const url = new URL(api + id + "/live", location.href);
    if (round > 0) url.searchParams.set("round", round);
    url.protocol = location.protocol === "https:" ? "wss:" : "ws:";
    const socket = room.socket = new WebSocket(url);
    const monitor = () => {
      clearTimeout(room.watchdog);
      room.watchdog = setTimeout(() => socket.close(), 45000);
    };
    monitor();
    socket.onmessage = ({ data }) => {
      if (current !== room) return;
      monitor();
      const state = JSON.parse(data);
      const { unchanged, error } = state;
      if (state.delivered) return delivered(state.round, state.ply);
      if (unchanged) return;
      if (error) {
        leave();
        return status("This game is private. Open your invitation or return in the browser you used to play.");
      }
      if (room.move && (room.move.round !== state.round ||
          state.history.length - 1 > room.move.expected_move)) {
        clearTimeout(room.confirmation);
        room.move = undefined;
      }
      room.delay = 500;
      receive(data);
    };
    socket.onclose = () => {
      clearTimeout(room.watchdog);
      clearTimeout(room.confirmation);
      room.move = undefined;
      retry();
    };
  };
  open();
}

export function acknowledge(id, round, ply) {
  const socket = current?.socket;
  if (current?.id === id && socket?.readyState === WebSocket.OPEN) {
    socket.send(JSON.stringify({ round, ply }));
  }
}

export function remember_room(id) {
  try { localStorage.setItem("hnefatafl.last", id); } catch {}
}

export function last_room() {
  try {
    const id = localStorage.getItem("hnefatafl.last");
    if (/^[A-Z2-7]{8}$/.test(id)) return id;
  } catch {}
  return "";
}

function command(path, body, failed, message) {
  const room = current;
  post(path, body).catch(() => {
    if (current !== room) return;
    failed(message);
    room?.socket?.close();
  });
}

export function move(id, round, from, to, expected_move, failed) {
  const room = current;
  if (room?.id !== id) return;
  const move = room.move = { round, from, to, expected_move, command_id: crypto.randomUUID() };
  // The socket may win the race with HTTP. A late timeout must never roll
  // back a confirmed position or disconnect a later turn.
  const resync = () => {
    if (room !== current || room.move !== move) return;
    failed("Move not confirmed. Checking the latest board…");
    room.socket.close();
  };
  post(id + "/move", move).then(() => {
    if (room === current && room.move === move) {
      room.confirmation = setTimeout(resync, 2500);
    }
  }).catch(resync);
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
