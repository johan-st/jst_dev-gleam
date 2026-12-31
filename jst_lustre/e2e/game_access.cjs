// Run through TestGameBrowser. Only disposable accounts on the test server.
const assert = require("node:assert/strict");
const { chromium } = require("playwright-core");
const baseURL = process.argv[2];
assert.match(baseURL, /^http:\/\/127\.0\.0\.1:\d+$/);
const api = "/api/games/hnefatafl/";
const setup = "/games/hnefatafl";
const password = "local-sample-only";
const button = (p, name) => p.getByRole("button", { name, exact: true });
const visible = (p, text) => p.getByText(text).first().waitFor();
const absent = async (p, text) => assert.equal(await p.getByText(text).count(), 0, text);

async function call(ctx, path, options = {}, expected = 200) {
  // Chrome sends secure cookies to the loopback fixture. Playwright's API
  // client omits them on HTTP, so mirror the isolated browser for this origin.
  assert.equal(new URL(path, baseURL).origin, baseURL);
  const fixtureCookies = await (ctx.context?.() ?? ctx).cookies();
  const response = await ctx.request.fetch(path, {
    ...options, maxRedirects: 0,
    headers: { cookie: fixtureCookies.map(c => c.name + "=" + c.value).join("; ") },
  });
  assert.equal(response.status(), expected, path);
  return response;
}

async function post(ctx, path, data, expected = 200) {
  return call(ctx, api + path, { method: "POST", data }, expected);
}

async function adminChange(admin, fields) {
  const path = "/admin/users/data";
  const { Revision } = await (await call(admin, path)).json();
  return (await call(admin, path, {
    method: "POST", form: { revision: Revision, ...fields },
  })).json();
}

async function register(admin, username) {
  const email = username + "@example.test";
  const { Link } = await adminChange(admin, { op: "invite", role: "User", email });
  await call(admin, "/join/accept", {
    method: "POST", form: { username, password, email, token: Link.split("#")[1] },
  });
}

async function login(p, username) {
  await button(p, "Sign In").first().click();
  await p.locator("input[type=text]:visible").first().fill(username);
  await p.locator("input[type=password]").fill(password);
  const response = p.waitForResponse(r => r.url() === baseURL + "/api/auth" && r.request().method() === "POST");
  await p.keyboard.press("Enter");
  const result = await response;
  assert.equal(result.status(), 200);
  const { subject } = await result.json();
  assert.ok(subject);
  assert.equal((await (await call(p, "/api/auth")).json()).subject, subject);
  return subject;
}

async function logout(p) {
  await p.locator("nav button").first().click();
  await button(p, "Logout").click();
  await visible(p, "Play as a guest");
  await call(p, "/api/auth", {}, 401);
  await call(p, api + "mine", {}, 401);
  await absent(p, "Your games");
}

async function create(p) {
  await p.goto(setup);
  await button(p, "Create private game").click();
  await visible(p, "Waiting for opponent");
  await absent(p, "New game");
  const room = p.url();
  const id = new URL(room).pathname.split("/").pop();
  assert.match(id, /^[A-Z2-7]{8}$/);
  await p.getByText("Share", { exact: true }).click();
  const playerLink = p.getByLabel("Player link", { exact: true });
  await playerLink.waitFor();
  assert.equal(await p.getByRole("button", { name: "Copy player link", exact: true }).count(), 1);
  const join = await playerLink.inputValue();
  const watch = await p.getByLabel("Spectator link", { exact: true }).inputValue();
  assert.ok(join.startsWith(room + "#join=") && watch.startsWith(room + "#watch="));
  await p.keyboard.press("Escape");
  await playerLink.waitFor({ state: "hidden" });
  assert.equal(await p.evaluate(() => document.activeElement.id), "game-share");
  return { room, id, join, watch };
}

// Compare document positions, even if mobile Chrome scrolls to the join button.
async function roomLayout(p) {
  return p.evaluate(() => {
    if (document.documentElement.scrollWidth > innerWidth) throw new Error("Horizontal overflow");
    return [".hf-rim", '[aria-label="Game sound"]'].map(selector => {
      const r = document.querySelector(selector).getBoundingClientRect();
      return [r.left + scrollX, r.top + scrollY, r.width, r.height];
    });
  });
}

async function play(p, id, from, to) {
  await p.locator('button[aria-label^="' + from + ' "]').click();
  const result = p.waitForResponse(r => r.url().endsWith(id + "/move"));
  await button(p, to + " move here").click();
  assert.equal((await result).status(), 200);
}

async function computerGames(board, lobby, guest) {
  const opponent = board.getByRole("combobox", { name: "Opponent" });
  const start = button(board, "Play against computer");
  await board.goto(setup);
  await opponent.selectOption({ label: "Challenge jst" });
  await button(board, "Send challenge").waitFor();
  await opponent.selectOption({ label: "Computer" });
  const [creation] = await Promise.all([
    board.waitForRequest(r => r.url() === baseURL + api + "create" && r.method() === "POST"),
    start.press("Enter"),
  ]);
  assert.deepEqual(creation.postDataJSON(), { side: "defenders", computer: true });
  await board.getByTitle("You · Defenders to move").waitFor();
  const room = board.url();
  const id = new URL(room).pathname.split("/").pop();
  await visible(lobby, "Hnefatafl · Computer");
  await visible(lobby, id);
  await guest.goto(room);
  await visible(guest, "This game is private");
  await board.getByText("Share", { exact: true }).click();
  const watch = await board.getByLabel("Spectator link", { exact: true }).inputValue();
  assert.ok(watch.startsWith(room + "#watch="));
  assert.equal(await board.getByLabel("Player link", { exact: true }).count(), 0);
  await board.keyboard.press("Escape");
  await guest.goto(watch);
  await visible(guest, "Game log");
  assert.ok(await button(guest, "E3 defender").isDisabled());

  await play(board, id, "E3", "D3");
  // The socket may send both moves together. Read the turn and label in one render.
  const turn = await board.getByLabel("Review move").evaluate(slider => {
    const computer = document.querySelector('[title="Computer · Attackers to move"]');
    return {
      ply: slider.value,
      thinking: computer?.textContent,
      clipped: Array.from(computer?.querySelectorAll("span") ?? []).some(s => s.scrollWidth > s.clientWidth),
      receipt: document.querySelector('[title*="Waiting for delivery"]') !== null,
    };
  });
  if (turn.ply === "1") {
    assert.match(turn.thinking, /Computer is thinking/);
    assert.equal(turn.clipped, false);
  }
  assert.equal(turn.receipt, false);
  await visible(board, "Move 2 of 2");
  await visible(guest, "Move 2 of 2");
  await button(board, "Previous move").press("Enter");
  await visible(board, "Move 1 of 2");
  await board.reload();
  await visible(board, "Move 2 of 2");
  await board.getByTitle("You · Defenders to move").waitFor();

  const wide = board.viewportSize();
  await board.setViewportSize({ width: 390, height: 844 });
  await board.goto(setup);
  await board.getByRole("button", { name: /^Attackers/ }).click();
  await opponent.selectOption({ label: "Computer" });
  await start.click();
  await visible(board, "Move 1 of 1");
  await board.getByTitle("You · Attackers to move").waitFor();
  assert.ok(await board.getByRole("button", { name: /^[A-I][1-9] attacker$/, disabled: false }).count());
  await roomLayout(board);
  await board.setViewportSize(wide);
  console.log("PASS computer opening, reply, replay, refresh, private spectator link and mobile setup");
}

async function run(browser) {
  const admin = await browser.newContext({ baseURL });
  await call(admin, "/api/auth", { method: "POST", data: { username: "johan-st", password } });
  await register(admin, "alice");
  await register(admin, "bob");
  const shared = await browser.newContext({ baseURL });
  const lobby = await shared.newPage();
  const board = await shared.newPage();
  const guest = await browser.newPage({ baseURL, viewport: { width: 390, height: 844 } });
  const viewer = await browser.newPage({ baseURL });
  const errors = [];
  let revoked = false;
  let boardUpdates = 0;
  board.on("websocket", socket => {
    if (!socket.url().endsWith("/live") || !socket.url().includes(api)) return;
    socket.on("framereceived", ({ payload }) => {
      if (!JSON.parse(payload).history) return;
      boardUpdates++;
      if (revoked) errors.push("Board position delivered after role revocation");
    });
  });
  for (const p of [lobby, board, guest, viewer]) {
    p.setDefaultTimeout(7500);
    p.on("pageerror", e => errors.push(e.message));
  }
  await lobby.goto("/games");
  await visible(lobby, "Play as a guest");
  await visible(lobby, "Start a game");
  await guest.goto(setup);
  await visible(guest, "Create private game");
  const guestOpponent = guest.getByRole("combobox", { name: "Opponent" });
  assert.equal(await guestOpponent.locator('option[value="computer"]').count(), 0);
  await guestOpponent.selectOption({ label: "Challenge jst" });
  await button(guest, "Send challenge").waitFor();
  await post(guest, "session", {}, 204);
  await post(guest, "create", { side: "defenders" }, 403);
  await post(guest, "create", { side: "attackers", computer: true }, 403);
  for (const path of ["mine", "members", "members/live"]) await call(guest, api + path, {}, 401);
  console.log("PASS guest setup and private directory restrictions");

  const newHost=await browser.newPage({baseURL});
  const newGuest=await browser.newPage({baseURL});
  const match=await create(newHost);
  await newGuest.goto(match.join);
  await button(newGuest,"Join game").click();
  await visible(newGuest,"Game log");
  await newHost.reload();
  await play(newHost,match.id,"E3","D3");
  await play(newGuest,match.id,"E2","C2");
  await newHost.close();
  await newGuest.close();
  console.log("PASS guest hosting, private guest joins and moves on reload");
  const alice = await login(lobby, "alice");
  await visible(lobby, "No games or invitations");
  await computerGames(board, lobby, guest);
  const { room, id, join, watch } = await create(board);
  await visible(lobby, id);
  await guest.goto(room);
  await visible(guest, "This game is private");
  await post(guest, id + "/join", { token: watch.split("=")[1] }, 403);
  await guest.goto(join);
  await button(guest, "Join game").waitFor();
  await guest.evaluate(() => document.fonts.ready);
  const invitationLayout = await roomLayout(guest);
  await button(guest, "Join game").click();
  await visible(guest, "Game log");
  assert.equal(guest.url(), room);
  assert.deepEqual(await roomLayout(guest), invitationLayout);
  await viewer.goto(watch);
  await visible(viewer, "Game log");
  assert.equal(viewer.url(), room);
  await absent(viewer, "New game");
  assert.equal(await guest.getByText("Share", { exact: true }).count(), 0);
  const move = { from: "E3", to: "D3", round: 1, expected_move: 0, command_id: "denied" };
  await post(viewer, id + "/move", move, 403);
  await post(viewer, id + "/report", {}, 403);
  await post(guest, "create", { side: "attackers" }, 403);
  await play(board, id, "E3", "D3");
  await guest.reload();
  await play(guest, id, "E2", "C2");
  await board.getByRole("tab", { name: /Chat/ }).click();
  await board.getByLabel("Message", { exact: true }).fill("alice-private-chat");
  await button(board, "Send").click();
  await visible(board, "alice-private-chat");
  await viewer.getByRole("tab", { name: /Chat/ }).click();
  await visible(viewer, "alice-private-chat");
  console.log("PASS private links, spectator restrictions, real moves, refresh and room chat");

  await logout(lobby);
  await absent(lobby, id);
  await visible(board, "This game is private");
  await absent(board, "alice-private-chat");
  await post(board, id + "/move", move, 403);
  const bob = await login(lobby, "bob");
  assert.notEqual(bob, alice);
  await visible(lobby, "No games or invitations");
  await absent(lobby, id);
  await board.reload();
  await visible(board, "This game is private");
  await absent(board, "alice-private-chat");
  await post(board, id + "/move", move, 403);
  const second = await create(board);
  await visible(lobby, second.id);
  await absent(lobby, id);
  await logout(lobby);
  await visible(board, "This game is private");
  assert.equal(await login(lobby, "alice"), alice);
  await visible(lobby, id);
  await absent(lobby, second.id);
  await board.goto(room);
  await visible(board, "Game log");
  console.log("PASS cross-tab logout and Alice → Bob → Alice in one browser profile");

  await post(admin, id + "/revoke_links", {});
  await visible(viewer, "This game is private");
  await absent(viewer, "alice-private-chat");
  await post(viewer, id + "/watch", { token: watch.split("=")[1] }, 403);
  await play(board, id, "D3", "E3");
  console.log("PASS live spectator and link revocation, players retained");

  await board.getByRole("tab", { name: /Chat/ }).click();
  await visible(board, "alice-private-chat");
  assert.ok(boardUpdates > 0);
  await adminChange(admin, { op: "assign", id: alice, role: "" });
  revoked = true;
  await play(guest, id, "C2", "B2");
  await visible(board, "Game access unavailable");
  await visible(lobby, "Your role does not allow access to games");
  await absent(board, "alice-private-chat");
  await absent(lobby, id);
  for (const path of ["mine", "members", "members/live"]) await call(board, api + path, {}, 403);
  await call(board, api + id + "/live", {}, 403);
  await post(board, id + "/move", { ...move, expected_move: 4 }, 403);
  await post(board, "create", { side: "attackers" }, 403);
  await board.reload();
  await visible(board, "Game access unavailable");
  assert.deepEqual(errors, []);
  console.log("PASS live role revocation, cached game/chat cleared, reads and writes denied after refresh");
}

(async () => {
  const browser = await chromium.launch({ channel: "chrome" });
  try {
    await run(browser);
  } finally {
    await browser.close();
  }
})().catch(err => { console.error(err); process.exitCode = 1; });
