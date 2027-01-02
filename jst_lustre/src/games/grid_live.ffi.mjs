import { ensureVisitor } from "../visitor.ffi.mjs";

// A tab remembers only an opaque room ID. Possession of that ID does not
// authorize a seat. Private invite proofs travel in a fragment, never a URL query.
const key = "jst.grid.room";
let channel;

function invitation() {
  const match = /^#grid-(join|watch)=([A-Z2-7]{26})\.([A-Za-z0-9_-]{43})$/.exec(location.hash);
  return match && { Mode: match[1], ID: match[2], Token: match[3] };
}

function remembered() {
  try {
    return sessionStorage.getItem(key) || "";
  } catch {
    return "";
  }
}

function remember(id) {
  try {
    if (id) sessionStorage.setItem(key, id);
    else sessionStorage.removeItem(key);
  } catch {}
}

export function entry() {
  return invitation()?.Mode || (remembered() ? "resume" : "");
}

export function close(clear) {
  const old = channel;
  channel = undefined;
  old?.socket?.close();
  clearTimeout(old?.retry);
  clearTimeout(old?.watchdog);
  if (old?.raf) cancelAnimationFrame(old.raf);
  if (clear) {
    remember("");
    if (invitation()) history.replaceState(history.state, "", location.pathname);
  }
}

export function send(order) {
  if (channel?.socket?.readyState === WebSocket.OPEN) channel.socket.send(JSON.stringify(order));
}

export async function copy(link, done) {
  try {
    await navigator.clipboard.writeText(link);
    done(link);
  } catch {
    done("");
  }
}

async function session() {
  const response = await fetch("/api/games/grid/session", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: "{}",
    signal: AbortSignal.timeout(6000),
  });
  if (!response.ok) throw new Error("session");
}

export function connect(mode, receive, status) {
  const invite = invitation();
  let hello =
    mode === "watch" || mode === "join"
      ? invite
      : { Mode: mode, ID: mode === "resume" ? remembered() : "" };
  close(false);
  if (!hello) {
    status("fatal", "The invitation is incomplete.");
    return;
  }
  const c = (channel = {});
  let failures = 0,
    seat = 0,
    join = "",
    watch = "";
  const url = (type, id, token) =>
    token ? location.origin + "/games/grid#grid-" + type + "=" + id + "." + token : "";
  function open() {
    if (channel !== c) return;
    const socket = (c.socket = new WebSocket(
      (location.protocol === "https:" ? "wss://" : "ws://") +
        location.host +
        "/api/games/grid/live",
    ));
    const current = () => channel === c && c.socket === socket;
    const watchdog = () => {
      clearTimeout(c.watchdog);
      c.watchdog = setTimeout(() => {
        if (current()) socket.close();
      }, 10000);
    };
    watchdog();
    socket.onopen = () => {
      if (current()) socket.send(JSON.stringify(hello));
    };
    socket.onmessage = (event) => {
      if (!current()) return;
      watchdog();
      const msg = JSON.parse(event.data);
      if (msg.Fatal) {
        status("fatal", msg.Fatal);
        close(true);
        return;
      }
      if (msg.Err) {
        status("error", msg.Err);
        return;
      }
      if (msg.ID) {
        seat = msg.Side;
        join = url("join", msg.ID, msg.Join);
        watch = url("watch", msg.ID, msg.Watch);
        if (seat !== 2) {
          hello = { Mode: "resume", ID: msg.ID };
          remember(msg.ID);
          if (invitation()) history.replaceState(history.state, "", location.pathname);
        }
      }
      const frame = msg.Frame;
      if (!frame) return;
      failures = 0;
      c.frame = frame;
      c.arrived = performance.now();
      receive(JSON.stringify(frame), seat, join, watch);
      if (!c.raf) c.raf = requestAnimationFrame((now) => paint(c, now));
    };
    socket.onclose = () => {
      if (!current()) return;
      clearTimeout(c.watchdog);
      if (++failures > 5 || !hello.ID) {
        status("fatal", "Connection lost. Start a new match.");
        return;
      }
      status("retry", "Reconnecting…");
      c.retry = setTimeout(open, Math.min(4000, 300 * 2 ** failures));
    };
  }
  ensureVisitor(session, crypto.randomUUID(), "grid")
    .then(open)
    .catch(() => {
      if (channel === c) status("fatal", "Could not open a game session. Please retry.");
    });
}

// The canvas is transient decoration over the same SVG and native controls.
// Interpolation is capped at one snapshot. No client timer advances the game.
function paint(c, now) {
  if (channel !== c) return;
  const f = c.frame,
    canvas = document.getElementById("grid-motion");
  if (canvas) {
    const scale = Math.min(2, window.devicePixelRatio || 1);
    const width = Math.round(canvas.clientWidth * scale),
      height = Math.round(canvas.clientHeight * scale);
    if (canvas.width !== width || canvas.height !== height) {
      canvas.width = width;
      canvas.height = height;
    }
    const ctx = canvas.getContext("2d");
    ctx.setTransform(width / 960, 0, 0, height / 720, 0, 0);
    ctx.clearRect(0, 0, 960, 720);
    const tick = f.Tick + Math.max(0, Math.min(1, (now - c.arrived) / f.StepMillis));
    const nodes = new Map(f.Nodes.map((n) => [n.ID, n]));
    const colors = ["#65ffdc", "#ff85b4"];
    const reduced = matchMedia("(prefers-reduced-motion: reduce)").matches;
    const dot = (a, b, t, r, color, glow) => {
      ctx.fillStyle = color;
      ctx.shadowColor = color;
      ctx.shadowBlur = glow;
      ctx.beginPath();
      ctx.arc(a.X + (b.X - a.X) * t, a.Y + (b.Y - a.Y) * t, r, 0, Math.PI * 2);
      ctx.fill();
    };
    if (f.Winner === -1 && f.Ready) {
      for (const line of f.Lines) {
        const a = nodes.get(line.A), b = nodes.get(line.B);
        if (line.Left > 0) {
          const t = 1 - line.Left / line.Cost;
          dot(a, b, line.From === line.A ? t : 1 - t, 6, "#ffbf6a", 8);
        }
        if (line.Stopped) {
          const stop = (line.StopX - a.X) / (b.X - a.X);
          dot(a, b, stop, 10, "#f59e0b", 12);
          dot(a, b, stop, 5, "#fef3c7", 3);
        }
      }
      // Only draw actual paid packets. Identical departure ticks can
      // put several dots abreast on a widened conduit.
      const packets = f.Dots || [];
      const groups = new Map();
      for (const p of packets) {
        const [from, to] = p.Path;
        const key = from + "/" + to + "/" + p.Start;
        if (!groups.has(key)) groups.set(key, []);
        groups.get(key).push(p);
      }
      for (const group of groups.values()) {
        const first = group[0];
        const a = nodes.get(first.Path[0]), b = nodes.get(first.Path[1]);
        const t = reduced ? 0.5 : Math.min(1, (tick - first.Start) / (first.End - first.Start));
        const length = Math.hypot(b.X - a.X, b.Y - a.Y);
        for (let i = 0; i < group.length; i++) {
          const offset = (i - (group.length - 1) / 2) * 13 / length;
          const radius = 4 + 3 * group[i].Amount / 10;
          ctx.save();
          ctx.translate((b.Y - a.Y) * offset, (a.X - b.X) * offset);
          dot(a, b, t, radius + 2, "#09090b", 0);
          dot(a, b, t, radius, colors[a.Side], 9);
          dot(a, b, t, 2.5, "#fff", 1);
          ctx.restore();
        }
      }
      // A shield can itself take damage between blocks. Show the latest event.
      for (const n of f.Nodes) {
        const blockedAt = n.BlockAt;
        const guard = blockedAt > n.HitAt;
        const eventTick = guard ? blockedAt : n.HitAt;
        const age = tick - eventTick;
        if (!reduced && eventTick > 0 && age >= 0 && age < 7) {
          ctx.save();
          ctx.shadowBlur = 0;
          ctx.strokeStyle = guard ? "#93c5fd" : "#fb923c";
          ctx.lineWidth = 7;
          ctx.globalAlpha = 1 - age / 7;
          ctx.beginPath();
          ctx.arc(n.X, n.Y, 46 + age * (guard ? 18 : 6), 0, 2 * Math.PI);
          ctx.stroke();
          ctx.restore();
        }
      }
      f.Shots.forEach((p) => {
        const side = p.Side;
        const a = nodes.get(p.From),
          b = nodes.get(p.To);
        if (!a || !b) return;
        // The server has already applied this volley. Only the tracer moves.
        const phase = reduced ? 1 : Math.min(1, (tick - p.Tick) / 4);
        for (let j = 0; j < p.Count; j++) {
          const wall = p.Stops?.[j];
          const end = wall ? (wall - a.X) / (b.X - a.X) : 1;
          const t = Math.min(end, phase);
          if (!reduced)
            for (let i = 8; i > 0; i--)
              dot(a, b, Math.max(0, t - i * 0.012), 12 - i, colors[side], 8);
          dot(a, b, t, 14, wall && t === end ? "#ffbf6a" : colors[side], 14);
          dot(a, b, t, 7, "#fff", 2);
        }
      });
    }
  }
  c.raf = c.frame.Winner === -1 ? requestAnimationFrame((time) => paint(c, time)) : 0;
}

// The map's camera can rotate independently of world-space targeting.
export function bearing(x, y) {
  return (Math.round(Math.atan2(y, x) * 180 / Math.PI) + 360) % 360;
}
