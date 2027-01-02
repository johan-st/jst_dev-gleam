// Run through TestGameBrowser. Only disposable accounts on the test server.
const assert = require("node:assert/strict");
const { chromium } = require("playwright-core");
const baseURL = process.argv[2];
assert.match(baseURL, /^http:\/\/127\.0\.0\.1:\d+$/);
const api = "/api/games/hnefatafl/";
const setup = "/games/hnefatafl";
const password = "sample+1";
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

async function registerMembers(browser, admin) {
  const page = await admin.newPage();
  const mobile = { width: 390, height: 844 };
  const desktop = page.viewportSize();
  const invites = "/admin/users?tab=invites";
  await page.goto(invites);
  await visible(page, "Sign in to manage users and roles.");
  await login(page, "johan-st");
  const field = page.getByLabel(/^Invitation ID/);
  await field.waitFor();
  assert.equal(page.url(), baseURL + invites);
  assert.equal(await page.locator('input[name="email"]').count(), 0);

  for (const [username, reference, adminSize, size] of [
    ["alice", "Member-042", desktop, mobile],
    ["bob", "Member-043", mobile, desktop],
  ]) {
    await page.setViewportSize(adminSize);
    await field.fill(reference);
    await field.press("Enter");
    const receipt = page.getByLabel("Invitation link", { exact: true });
    await receipt.waitFor();
    const link = await receipt.inputValue();
    assert.ok(link.startsWith(baseURL + "/join#") && !link.includes(reference));
    assert.equal(await page.getByText("Invitation ID · " + reference, { exact: true }).count(), 2);
    assert.equal(await field.inputValue(), "");
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));

    const guest = await browser.newPage({ baseURL, viewport: size });
    await guest.goto(link);
    const join = guest.locator('form[action="/join/accept"]');
    await join.waitFor();
    assert.equal(guest.url(), baseURL + "/join");
    await absent(guest, reference);
    assert.ok(await guest.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    const required = await join.locator("input:required").evaluateAll(inputs => inputs.map(i => i.name));
    assert.deepEqual(required, ["username", "password"]);
    for (const name of ["email", "first_name", "last_name", "birthday"]) {
      assert.equal(await join.locator('[name="' + name + '"]').inputValue(), "");
    }
    // Alice joins with credentials alone, then changes every profile field.
    const original = username === "alice" ? "before-rename" : username;
    const secret = join.locator('[name="password"]');
    const createAccount = button(guest, "Create account");
    let submitted = 0;
    guest.on("request", r => {
      if (r.url() === baseURL + "/join/accept") submitted++;
    });
    assert.ok(await createAccount.isDisabled());
    await join.locator('[name="username"]').fill("JOHAN-ST");
    await secret.fill("123456🔑");
    await visible(guest, "Add 1 more character.");
    assert.equal(await secret.getAttribute("aria-invalid"), "true");
    assert.ok(await createAccount.isDisabled());
    await secret.press("Enter");
    await join.dispatchEvent("submit", { cancelable: true, bubbles: true });
    await secret.press("x");
    await join.locator("#password-error").waitFor({state: "detached"});
    assert.ok(await createAccount.isEnabled());
    assert.equal(submitted, 0);
    await createAccount.press("Enter");
    const alert = join.getByRole("alert");
    await alert.waitFor();
    assert.equal(submitted, 1);
    assert.ok(await createAccount.isDisabled());
    assert.match(await alert.innerText(), /username is taken.*Reference [A-Z2-7]{10}/);
    assert.equal(await join.locator('[name="username"]').inputValue(), "JOHAN-ST");
    assert.equal(await join.locator('[name="password"]').inputValue(), "");
    assert.equal(guest.url(), baseURL + "/join");
    await absent(guest, reference);
    await join.locator('[name="username"]').fill(original);
    if (username === "bob") {
      await join.locator('[name="email"]').fill("bob@example.test");
      await join.locator('[name="first_name"]').fill("Robert");
      await join.locator('[name="last_name"]').fill("Walker");
      await join.locator('[name="birthday"]').fill("1992-02-29");
    }
    await join.locator('[name="password"]').fill(password);
    await button(guest, "Create account").press("Enter");
    await visible(guest, "Account created.");
    await absent(guest, reference);
    await guest.goto(link);
    await join.locator('[name="username"]').fill(original);
    await join.locator('[name="password"]').fill(password);
    await button(guest, "Create account").press("Enter");
    await visible(guest, "This invitation has already been used.");
    assert.equal(await join.count(), 0);
    await absent(guest, reference);
    await visible(page, "No pending invitations.");
    await page.getByRole("link", { name: /^People \(/ }).click();
    await page.getByLabel("Find people").fill(reference.toLowerCase());
    await visible(page, "Invitation ID · " + reference);
    await visible(page, original);
    await absent(page, "johan-st@example.test");
    if (username === "alice") {
      await guest.goto("/profile");
      await login(guest, original);
      await guest.locator("#username").waitFor();
      await absent(guest, reference);
      const current = guest.getByPlaceholder("Current password", {exact: true});
      const next = guest.locator("#password");
      const confirm = guest.getByPlaceholder("Confirm new password", {exact: true});
      const change = button(guest,"Change Password");
      await current.fill(password);
      for (const [invalid, hint] of [["abcde1!", "Add 1 more character."], ["abcdefg1", "Add a special character"], ["abcdefg!", "Add a number."]]) {
        await next.fill(invalid);
        await confirm.fill(invalid);
        await visible(guest, hint);
        assert.ok(await change.isDisabled());
      }
      for (const [before, after] of [[password, "updated1!"], ["updated1!", password]]) {
        await current.fill(before);
        await next.fill(after);
        await confirm.fill(after);
        await change.press("Enter");
        await visible(guest, "Password changed successfully.");
        assert.equal(await next.inputValue(), "");
      }
      assert.ok(await guest.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
      await guest.locator("#username").fill(username);
      await guest.locator("#first_name").fill("Alice");
      await guest.locator("#last_name").fill("Larsson");
      await guest.locator("#email").fill("alice@example.test");
      await guest.locator("#birthday").fill("1995-05-04");
      await button(guest, "Save Changes").press("Enter");
      await visible(guest, "Profile updated.");
      await visible(page, "Alice Larsson");
      await visible(page, "alice@example.test");
      await visible(page, "1995-05-04");
      await absent(page, original);
      await guest.reload();
      await guest.locator("#username").waitFor();
      assert.equal(await guest.locator("#username").inputValue(), username);
      assert.equal(await guest.locator("#birthday").inputValue(), "1995-05-04");
      for (const id of ["email", "first_name", "last_name", "birthday"]) {
        await guest.locator("#" + id).fill("");
      }
      await button(guest, "Save Changes").click();
      await visible(guest, "Profile updated.");
      await page.getByText("Alice Larsson", { exact: false }).waitFor({ state: "detached" });
      await absent(page, "alice@example.test");
      await absent(page, "1995-05-04");
      await visible(page, "Invitation ID · " + reference);
      await visible(page, username);
    } else {
      await visible(page, "bob@example.test");
      await visible(page, "Robert Walker");
      await visible(page, "1992-02-29");
    }
    await guest.close();
    await page.getByRole("link", { name: /^Invitations \(/ }).click();
    await field.fill(reference.toUpperCase());
    await button(page, "Create link").click();
    await visible(page, "This invitation ID is already in use.");
    assert.equal(await field.inputValue(), reference.toUpperCase());
  }
  await page.close();
  console.log("PASS optional signup details, profile edits and clears, stable invitation IDs in live People search");
}

async function login(p, username) {
  await button(p, "Sign in").first().click();
  await p.locator("#login-username-input").fill(username);
  await p.locator("input[type=password]").fill(password);
  const response = p.waitForResponse(r => r.url() === baseURL + "/api/auth" && r.request().method() === "POST");
  await p.locator("input[type=password]").press("Enter");
  const result = await response;
  assert.equal(result.status(), 200);
  const { subject } = await result.json();
  assert.ok(subject);
  assert.equal((await (await call(p, "/api/auth")).json()).subject, subject);
  return subject;
}

async function logout(p) {
  await p.locator("nav button").first().click();
  await button(p, "Sign out").click();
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

async function computerControls(board, guest, room, id) {
  const panel = board.getByRole("tab", {name: "Computer", exact: true});
  const log = board.getByRole("tab", {name: "Game log"});
  const difficulty = board.getByLabel("Difficulty", {exact: true});
  const seed = board.getByLabel("Seed", {exact: true});
  const time = board.getByLabel("Time (ms)");
  const steps = board.getByLabel("Steps", {exact: true});
  const top = board.getByLabel("Top moves", {exact: true});
  const odds = board.getByLabel("Odds", {exact: true});
  const rounds = board.getByLabel("Round in this room");
  const fork = button(board, "Branch from here");
  const picker = () => rounds.locator("option:checked").textContent();
  const reply = () => board.locator(".hf-log .hf-notation").first().innerText();
  await absent(guest, "Branch from here");
  assert.equal(await guest.getByRole("tab", {name: "Computer"}).count(), 0);
  await post(guest, id + "/branch", {round:1,source_round:1,expected_move:0}, 403);
  const traffic = [];
  const track = r => traffic.push(r.url());
  board.on("request", track);
  board.on("websocket", track);
  await log.press("ArrowRight");
  await board.waitForURL(room + "?tab=computer");
  await difficulty.waitFor();
  assert.equal(await difficulty.inputValue(), "Normal");
  await button(board, "Use move 2’s settings and step count").click();
  await button(board, "Apply settings").waitFor();
  assert.equal(await time.inputValue(), "0");
  assert.ok(Number(await steps.inputValue()) > 0);
  await button(board, "Discard changes").click();
  await button(board, "Settings saved").waitFor();
  await difficulty.selectOption("Easy");
  await button(board, "Apply settings").waitFor();
  assert.equal(await top.inputValue(), "8");
  await time.fill("5001");
  await visible(board,"Time must be a whole number");
  await time.fill("0");
  await steps.fill("0");
  await visible(board,"Set a time limit");
  await steps.fill("1200");
  await board.getByLabel("Max depth", {exact:true}).fill("16");
  await odds.selectOption("log");
  await board.getByLabel("Coefficient", {exact:true}).fill("2.5");
  await visible(board,"Rank 1 is 6.2× as likely as rank 8.");
  await top.fill("1");
  await visible(board, "Top 1 always plays the highest-ranked move.");
  await top.press("End");
  await top.press("2");
  await visible(board, "Rank 1 is 7.2× as likely as rank 12.");
  assert.equal(await odds.inputValue(), "log");
  assert.equal(await board.getByLabel("Coefficient", {exact: true}).inputValue(), "2.5");
  await top.fill("8");
  await seed.fill("1234");
  await log.click();
  assert.ok(await fork.isDisabled());
  await panel.click();
  assert.equal(await seed.inputValue(), "1234");
  board.off("request", track);
  board.off("websocket", track);
  assert.deepEqual(traffic, []);
  const saving = board.waitForRequest(r => r.url().endsWith(id + "/computer"));
  await seed.fill("914");
  await seed.press("Enter");
  const request = await saving;
  assert.equal(request.postDataJSON().settings.seed, 914);
  assert.equal((await request.response()).status(), 200);
  await button(board, "Settings saved").waitFor();
  await board.reload();
  await seed.waitFor();
  assert.equal(await seed.inputValue(), "914");
  assert.equal(await odds.inputValue(),"log");
  await log.click();
  await button(board, "Previous move").click();
  await fork.click();
  await visible(board, "From Round 1 · Move 1");
  await visible(board, "Move 2 of 2");
  await visible(board, "1,200 steps");
  await visible(board, "Step limit");
  await visible(board, "Seed 914");
  const first = await reply();
  assert.match(await picker(), /↳ Round 1\.1/);
  await board.reload();
  await visible(board, "From Round 1 · Move 1");
  await rounds.selectOption("1");
  await visible(board, "Seed 1 · Normal");
  await button(board, "Previous move").click();
  await board.waitForURL(room + "?round=1&move=1");
  await panel.click();
  await board.waitForURL(room + "?tab=computer&round=1&move=1");
  await board.reload();
  await button(board, "Use move 2’s settings and step count").waitFor();
  await log.click();
  await atMove(board, 1, 2);
  assert.equal(await picker(), "Round 1");
  await fork.press("Enter");
  await visible(board, "Seed 914");
  assert.match(await picker(), /↳ Round 1\.2/);
  assert.equal(await reply(), first, "same seed and step count must repeat the reply");
  assert.equal(board.url(), room);
  await rounds.selectOption("2");
  await board.waitForURL(room + "?round=2");
  await board.reload();
  await visible(board, "From Round 1 · Move 1");
  assert.equal(await picker(), "↳ Round 1.1");
  await button(board, "Back to current game").click();
  await board.waitForURL(room);
  await board.getByTitle("You · Defenders to move").waitFor();
  assert.match(await picker(), /↳ Round 1\.2/);
  await button(board, "Starting position").click();
  await fork.click();
  await visible(board, "From ↳ Round 1.2 · Move 0");
  await board.getByTitle("You · Defenders to move").waitFor();
  assert.ok(await button(board, "E3 defender").isEnabled());
  await play(board, id, "E3", "F3");
  await visible(board, "Move 2 of 2");
  await visible(board, "1,200 steps");
  console.log("PASS computer settings, replay statistics, deterministic branches and archived positions");

  const other = await board.context().newPage();
  try {
    await panel.click();
    await other.goto(room + "?tab=computer");
    await button(other, "Settings saved").waitFor();
    await steps.fill("4321");
    const remoteSeed = other.getByLabel("Seed", {exact:true});
    await remoteSeed.fill("997");
    await button(other, "Apply settings").click();
    await visible(board, "Settings changed in another tab");
    assert.equal(await steps.inputValue(), "4321");
    await absent(board, "Apply settings");
    await button(board, "Keep draft").press("Enter");
    await button(board, "Apply settings").click();
    await button(board, "Settings saved").waitFor();
    await other.waitForFunction(() => Array.from(document.querySelectorAll('input[type="number"]')).some(i => i.value === "4321"));
    await steps.fill("5678");
    await remoteSeed.fill("998");
    await button(other, "Apply settings").click();
    await button(board, "Use saved settings").click();
    await button(board, "Settings saved").waitFor();
    assert.equal(await steps.inputValue(), "4321");
    assert.equal(await seed.inputValue(), "998");
  } finally {
    await other.close();
  }
  console.log("PASS two-tab settings conflict, draft retention and explicit discard");
}

const squares = '[aria-label="Hnefatafl board"] button';
const atMove = (page, move, total) =>
  page.getByText(`Move ${move} of ${total}`, { exact: true }).waitFor();

// Capture the original live position before the next move is played.
async function liveBoard(page, move) {
  await atMove(page, move, move);
  const cells = await page.locator(squares).evaluateAll(nodes => nodes.map(n => n.getAttribute("aria-label")));
  assert.equal(cells.length, 81);
  return cells;
}

// Keep the first mismatch, including a jump that corrects itself before the
// next Playwright assertion. The total move count is allowed to advance.
async function monitorReplay(page, room, move, total, board) {
  await atMove(page, move, total);
  const url = room + "?round=1&move=" + move;
  assert.equal(page.url(), url);
  const monitor = await page.evaluateHandle(({ squares, board, move, url }) => {
    const length = history.length;
    const slider = () => document.querySelector('[aria-label="Review move"]');
    function mismatch() {
      if (location.href !== url) return "URL changed to " + location.search;
      if (history.length !== length) return "browser history changed";
      const picker = document.querySelector('[aria-label="Game in this room"]');
      if (picker && picker.value !== "1") return "round changed to " + picker.value;
      if (slider()?.value !== move) return "slider changed to " + slider()?.value;
      const current = document.querySelector('[aria-label="Move history"] [aria-current="step"] > span');
      if (current?.textContent !== move) return "selected row changed to " + current?.textContent;
      const cells = document.querySelectorAll(squares);
      if (cells.length !== board.length) return "board size changed to " + cells.length;
      for (let i = 0; i < board.length; i++) {
        const label = cells[i].getAttribute("aria-label");
        if (label !== board[i]) return board[i] + " changed to " + label;
      }
      return null;
    }
    let first = null;
    function inspect() {
      if (first) return;
      const problem = mismatch();
      if (problem) first = `Move ${move} of ${slider()?.max}: ${problem}`;
    }
    inspect();
    const observer = new MutationObserver(inspect);
    observer.observe(document.body, { subtree: true, childList: true, attributes: true, characterData: true });
    return () => {
      observer.disconnect();
      inspect();
      return first;
    };
  }, { squares, board, move: String(move), url });
  return async label => {
    const failure = await monitor.evaluate(finish => finish());
    await monitor.dispose();
    assert.equal(failure, null, `${label} lost the round 1 replay. ${failure}`);
  };
}

async function replayAcrossRematch(host, guest, spectator, linked, { room, id, watch }) {
  // Both rounds use the legal repetition draw from worker_test.go. The players
  // swap sides at the rematch and make every move through the real board.
  const moves = ["E3D3", "E2C2", "D3E3", "C2B2", "E3D3", "B2C2", "D3E3", "C2B2", "E3D3", "B2C2"];
  const seats = [[host, guest], [guest, host]];
  const turn = (round, move) => {
    const player = seats[round - 1][(move - 1) % 2];
    const pair = moves[move - 1];
    return play(player, id, pair.slice(0, 2), pair.slice(2));
  };

  await spectator.goto(watch);
  await visible(spectator, "Game log");
  await turn(1, 1);
  const first = await liveBoard(spectator, 1);
  await turn(1, 2);
  for (const page of [guest, spectator]) {
    await atMove(page, 2, 2);
    await button(page, "Previous move").click();
  }
  const checkGuest = await monitorReplay(guest, room, 1, 2, first);
  const checkSpectator = await monitorReplay(spectator, room, 1, 2, first);
  // The spectator keeps the live subscription. A fresh tab with the same
  // spectator grant starts directly on the round-specific subscription.
  const [socket] = await Promise.all([
    linked.waitForEvent("websocket", ws => new URL(ws.url()).pathname === api + id + "/live"),
    linked.goto(spectator.url()),
  ]);
  const checkLink = await monitorReplay(linked, room, 1, 2, first);
  const firstRoundMove = async move => {
    await turn(1, move);
    await Promise.all([atMove(spectator, 1, move), atMove(linked, 1, move)]);
  };
  await firstRoundMove(3);
  await atMove(guest, 1, 3);
  await checkGuest("Guest after opponent's move");
  // Selecting the last numbered row resumes live play.
  await guest.getByLabel("Move history").locator("button").first().click();
  await atMove(guest, 3, 3);
  assert.equal(guest.url(), room);
  for (let move = 4; move <= 9; move++) await firstRoundMove(move);
  const ninth = await liveBoard(host, 9);
  await firstRoundMove(10);

  await button(host, "Offer rematch").click();
  await button(guest, "Accept rematch").waitFor();
  await button(host, "Previous move").click();
  const checkHost = await monitorReplay(host, room, 9, 10, ninth);
  await button(guest, "Accept rematch").click();
  for (const page of [host, spectator, linked]) {
    await button(page, "Back to current game").waitFor();
    const picker = page.getByLabel("Game in this room");
    assert.equal(await picker.inputValue(), "1");
    assert.equal(await picker.locator('option[value="2"]').count(), 1);
  }

  // The archived timeline stays at ten moves. Wait for an actual refresh
  // from the server so a disconnected replay cannot pass by staying still.
  const nextRoundMove = move => Promise.all([
    socket.waitForEvent("framereceived", ({ payload }) => {
      const frame = JSON.parse(payload);
      return frame.round === 1 && frame.current_round === 2 && frame.history?.length === 11;
    }),
    turn(2, move),
  ]);
  await nextRoundMove(1);
  await atMove(guest, 1, 1);
  await checkHost("Host across the rematch");
  await host.reload();
  const checkReload = await monitorReplay(host, room, 9, 10, ninth);
  await checkReload("Host after refresh");
  await switchReplayRounds(host, room);

  await nextRoundMove(2);
  await checkSpectator("Spectator across the rematch");
  await spectator.reload();
  const checkRefreshed = await monitorReplay(spectator, room, 1, 10, first);
  for (let move = 3; move <= 10; move++) {
    await nextRoundMove(move);
    await Promise.all([atMove(host, move, move), atMove(guest, move, move)]);
  }
  await checkLink("Shared link across both rounds");
  await checkRefreshed("Spectator after refresh");
  await button(spectator, "Back to current game").click();
  assert.deepEqual(await liveBoard(spectator, 10), await liveBoard(host, 10));
  assert.equal(await spectator.getByLabel("Game in this room").inputValue(), "2");
  assert.equal(spectator.url(), room);
  console.log("PASS player, spectator and shared replay keep all 81 squares, move, URL and history across 20 moves, rematch and refresh");
}

async function switchReplayRounds(host, room) {
  const picker = host.getByLabel("Game in this room");
  assert.equal(await picker.inputValue(), "1");
  const length = await host.evaluate(() => history.length);
  await host.getByLabel("Review move").press("ArrowLeft");
  await host.waitForURL(room + "?round=1&move=8");
  await button(host, "Latest move").click();
  await host.waitForURL(room + "?round=1");
  await button(host, "Back to current game").click();
  await atMove(host, 1, 1);
  assert.equal(host.url(), room);
  assert.equal(await picker.inputValue(), "2");
  // Hold the next subscription so we can exercise the old board during a switch.
  let release;
  const gate = new Promise(resolve => { release = resolve; });
  await host.route("**/api/games/hnefatafl/session", async route => {
    await gate;
    await route.continue();
  }, { times: 1 });
  const slider = host.getByLabel("Review move");
  try {
    await picker.selectOption("1");
    await visible(host, "Loading game 1");
    assert.ok(await picker.isEnabled());
    assert.ok(await slider.isDisabled());
    assert.ok(await button(host, "Previous move").isDisabled());
    assert.equal(await host.getByLabel("Move history").locator("button:enabled").count(), 0);
  } finally {
    release();
  }
  await atMove(host, 10, 10);
  assert.ok(await slider.isEnabled());
  assert.ok(await button(host, "Previous move").isEnabled());
  assert.equal(await host.getByLabel("Move history").locator("button:enabled").count(), 11);
  assert.equal(host.url(), room + "?round=1");
  await picker.selectOption("2");
  await atMove(host, 1, 1);
  assert.equal(host.url(), room);
  assert.equal(await host.evaluate(() => history.length), length);
  console.log("PASS replay through a rematch, archived refresh, keyboard seek and live return");
}

async function computerGames(board, lobby, guest) {
  const opponent = board.getByRole("combobox", { name: "Opponent" });
  const start = button(board, "Play against computer");
  await board.goto(setup);
  await opponent.selectOption({ label: "Open challenge" });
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
  await guest.goto(watch.replace("#watch=", "?round=0&move=-1#watch="));
  await visible(guest, "Game log");
  assert.equal(guest.url(), room, "clean the URL without losing spectator admission");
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
  const length = () => board.evaluate(() => history.length);
  const beforeReview = await length();
  const replay = room + "?round=1&move=1";
  assert.equal(board.url(), room);
  await button(board, "Previous move").press("Enter");
  await visible(board, "Move 1 of 2");
  assert.equal(board.url(), replay);
  await button(board, "Previous move").click();
  await board.waitForURL(room + "?round=1&move=0");
  await button(board, "Next move").click();
  await visible(board, "Move 1 of 2");
  assert.equal(board.url(), replay);
  assert.equal(await length(), beforeReview, "review steps should leave history untouched");
  const traffic = [];
  const track = r => traffic.push(new URL(r.url()).pathname);
  board.on("request", track);
  board.on("websocket", track);
  const rules = board.getByRole("tab", {name:"Rules", exact:true});
  await rules.click();
  await board.waitForURL(room + "?tab=rules&round=1&move=1");
  await rules.click();
  assert.equal(await length(), beforeReview + 1);
  await board.goBack();
  await visible(board, "Move 1 of 2");
  assert.equal(board.url(), replay);
  await board.goForward();
  await board.locator('[role="tab"][aria-selected="true"]').filter({hasText:"Rules"}).waitFor();
  const shared = board.url();
  await button(board, "Go to latest").click();
  await board.waitForURL(room + "?tab=rules");
  assert.equal(await length(), beforeReview + 1);
  await board.goBack();
  await visible(board, "Move 1 of 2");
  assert.equal(board.url(), replay);
  await board.goForward();
  await board.getByTitle("You · Defenders to move").waitFor();
  assert.equal(board.url(), room + "?tab=rules");
  board.off("request", track);
  board.off("websocket", track);
  assert.deepEqual(traffic, [], "changing tabs should reuse the board and chat");
  await guest.goto(shared);
  await guest.locator('[role="tab"][aria-selected="true"]').filter({hasText:"Rules"}).waitFor();
  await guest.getByRole("tab", {name:"Game log"}).click();
  await visible(guest, "Move 1 of 2");
  assert.equal(guest.url(), replay, "a shared replay should restore the selected move");
  await button(guest, "Latest move").click();
  await visible(guest, "Move 2 of 2");
  assert.equal(guest.url(), room);
  await guest.goto(room + "?move=0");
  await visible(guest, "Move 0 of 2");
  await guest.reload();
  await visible(guest, "Move 0 of 2");
  // Simulate a history entry saved by a client that kept an invalid round.
  await guest.evaluate(() => history.replaceState(history.state, "", "?round=0&move=0"));
  await guest.getByRole("tab", {name:"Rules", exact:true}).click();
  await guest.waitForURL(room + "?tab=rules&move=0");
  await guest.goBack();
  await visible(guest, "Move 0 of 2");
  assert.equal(guest.url(), room + "?move=0");
  await guest.goForward();
  await guest.waitForURL(room + "?tab=rules&move=0");
  await guest.getByRole("tab", {name:"Game log"}).click();
  await visible(guest, "Move 0 of 2");
  const beforeInvalid = await guest.evaluate(() => history.length);
  await guest.goto(room + "?round=0&move=-1");
  await visible(guest, "Move 2 of 2");
  assert.equal(guest.url(), room);
  assert.equal(await guest.evaluate(() => history.length), beforeInvalid + 1);
  await guest.goBack();
  await visible(guest, "Move 0 of 2");
  assert.equal(guest.url(), room + "?move=0");
  await guest.goto(room + "?round=99&move=1");
  await visible(guest, "Move 2 of 2");
  assert.equal(guest.url(), room);
  await board.goBack();
  await visible(board, "Move 1 of 2");
  const chatConnected = board.waitForEvent("websocket", ws => ws.url().includes("/api/chat/live?"));
  await board.reload();
  await visible(board, "Move 1 of 2");
  assert.equal(board.url(), replay);
  // A reloaded replay is subscribed to round 1. Wait for the new live
  // socket before checking that warm panel switches cause no requests.
  const liveReady = diagnostic(board, "game_ready", "direct");
  await button(board, "Go to latest").click();
  await liveReady;
  await visible(board, "Move 2 of 2");
  assert.equal(board.url(), room);
  await board.getByTitle("You · Defenders to move").waitFor();
  await chatConnected;

  await computerControls(board, guest, room, id);
  const wide = board.viewportSize();
  await board.setViewportSize({ width: 390, height: 844 });
  await board.goto(setup);
  await board.getByRole("button", { name: /^Attackers/ }).click();
  await opponent.selectOption({ label: "Computer" });
  await board.getByLabel("Difficulty", {exact:true}).selectOption("Easy");
  await start.click();
  await visible(board, "Move 1 of 1");
  await board.getByTitle("You · Attackers to move").waitFor();
  assert.ok(await board.getByRole("button", { name: /^[A-I][1-9] attacker$/, disabled: false }).count());
  await roomLayout(board);
  await board.getByRole("tab", {name:"Computer"}).click();
  assert.equal(await board.getByLabel("Difficulty", {exact:true}).inputValue(), "Easy");
  await roomLayout(board);
  await board.setViewportSize({width:320,height:680});
  await roomLayout(board);
  const tabGap = await board.getByRole("tablist", {name:"Game panels"}).evaluate(list => {
    const labels = list.querySelectorAll('[role="tab"] > span:first-child');
    return labels[1].getBoundingClientRect().left - labels[0].getBoundingClientRect().right;
  });
  assert.ok(tabGap >= 4, "tab labels need space at 320px");
  await board.getByLabel("Difficulty", {exact:true}).selectOption("Normal");
  await button(board, "Apply settings").waitFor();
  await board.getByLabel("Time (ms)").fill("5000");
  await button(board, "Apply settings").click();
  await button(board, "Settings saved").waitFor();
  await board.getByRole("tab", {name:"Game log"}).click();
  await button(board, "Starting position").click();
  await button(board, "Branch from here").click();
  await visible(board, "From Round 1 · Move 0");
  await board.getByTitle("Computer · Defenders to move").waitFor();
  // This fixture has a single worker. Give the next branch a short budget
  // and ensure it doesn't wait for the obsolete five-second search.
  await board.getByRole("tab", {name:"Computer"}).click();
  await board.getByLabel("Steps", {exact:true}).fill("1200");
  await button(board, "Apply settings").click();
  await button(board, "Settings saved").waitFor();
  await board.getByRole("tab", {name:"Game log"}).click();
  await button(board, "Branch from here").click();
  await board.getByText("1,200 steps").first().waitFor({timeout: 3000});
  await board.getByTitle("You · Attackers to move").waitFor();
  console.log("PASS a new branch cancels the previous search");
  await board.getByRole("tab", {name:"Computer"}).click();
  await board.getByLabel("Steps", {exact:true}).fill("0");
  await button(board, "Apply settings").click();
  await button(board, "Settings saved").waitFor();
  await board.getByRole("tab", {name:"Game log"}).click();
  await button(board, "Starting position").click();
  await button(board, "Branch from here").click();
  await board.getByRole("alert").filter({hasText:"5 s limit reached"}).waitFor({timeout: 10000});
  await board.getByTitle("You · Attackers to move").waitFor();
  await roomLayout(board);
  await board.reload();
  await board.getByRole("alert").filter({hasText:"5 s limit reached"}).waitFor();
  await board.setViewportSize(wide);
  console.log("PASS five-second cap, legal fallback and persistent warning");
  console.log("PASS computer opening, reply, replay, refresh, private spectator link and mobile setup");
}

// Hold the real, origin-wide cookie migration lock in another browser tab.
async function holdGuestLock(context) {
  const tab = await context.newPage();
  await tab.goto("/favicon.ico");
  await tab.evaluate(() => new Promise(held => {
    navigator.locks.request("jst.guest", () => new Promise(release => {
      window.releaseGuest = release;
      held();
    }));
  }));
  return async () => {
    await tab.evaluate(() => window.releaseGuest());
    await tab.close();
  };
}

function diagnostic(page, event, source) {
  return page.waitForResponse(r => r.url() === baseURL + "/api/diagnostics"
    && r.request().postDataJSON().event === event && r.request().postDataJSON().source === source
    && r.status() === 204);
}

async function memberJoinRecovery(browser, admin) {
  const context = await browser.newContext({ baseURL, viewport: { width: 390, height: 844 } });
  const recipient = await context.newPage();
  const host = await admin.newPage();
  recipient.setDefaultTimeout(7500);
  host.setDefaultTimeout(7500);
  // Lose the seat delta too. Only a fresh, authorized snapshot can confirm it.
  let accepting = "";
  let snapshotAttempt;
  await recipient.routeWebSocket(url => url.pathname === api + "mine", socket => {
    const server = socket.connectToServer();
    server.onMessage(data => {
      const frame = JSON.parse(data);
      if (accepting && frame.id === accepting) return;
      if (Array.isArray(frame) && frame.some(row => row.id === accepting && row.status === "playing")) {
        snapshotAttempt = new URL(socket.url()).searchParams.get("attempt");
      }
      socket.send(data);
    });
  });
  await recipient.goto("/games");
  await login(recipient, "bob");
  const { id } = await (await post(admin, "create", { username: "bob", side: "defenders" })).json();
  await host.goto(setup + "/" + id);
  await visible(host, "Game log");
  await button(recipient, "Accept").waitFor();
  const release = await holdGuestLock(context);
  let accepts = 0;
  let attempt;
  const history = await recipient.evaluate(() => window.history.length);
  await recipient.route("**/" + id + "/accept", async route => {
    accepts++;
    attempt = route.request().headers()["x-jst-attempt"];
    // Let the real server commit and publish the seat, then lose only the response.
    const saved = await route.fetch();
    assert.equal(saved.status(), 200);
    await route.abort("connectionreset");
  });
  const lost = diagnostic(recipient, "accept_unconfirmed", "member");
  const ready = diagnostic(recipient, "game_ready", "member");
  accepting = id;
  await button(recipient, "Accept").press("Enter");
  await visible(recipient, "Game log");
  assert.equal(recipient.url(), baseURL + setup + "/" + id);
  assert.equal(accepts, 1);
  assert.ok(attempt);
  assert.equal(snapshotAttempt, attempt);
  for (const response of await Promise.all([lost, ready])) {
    assert.equal(response.request().headers()["x-jst-attempt"], attempt);
    assert.equal(response.request().headers().referer, undefined);
    assert.deepEqual(Object.keys(response.request().postDataJSON()).sort(),
      ["elapsed_ms", "event", "hidden", "online", "page", "retries", "source"]);
    assert.ok(!response.request().postData().includes(id));
  }
  assert.equal(await recipient.evaluate(() => window.history.length), history + 1);
  await release();
  await play(host, id, "E3", "D3");
  await play(recipient, id, "E2", "C2");

  // A heartbeat without an initial board must not leave the page opening forever.
  let openings = 0;
  await recipient.routeWebSocket(url => url.pathname === api + id + "/live", socket => {
    if (++openings === 1) socket.send(JSON.stringify({ unchanged: true }));
    else socket.connectToServer();
  });
  recipient.setDefaultTimeout(16000);
  const stalled = diagnostic(recipient, "game_socket_timeout", "direct");
  const recovered = diagnostic(recipient, "game_ready", "direct");
  await recipient.reload();
  await visible(recipient, "Move 2 of 2");
  const [timeout, reopened] = await Promise.all([stalled, recovered]);
  assert.equal(openings, 2);
  assert.equal(timeout.request().headers()["x-jst-attempt"], reopened.request().headers()["x-jst-attempt"]);
  assert.equal(reopened.request().postDataJSON().retries, 1);
  await context.close();
  await host.close();
  console.log("PASS lost accept response and delta with blocked guest lock, one navigation, both seats playable on refresh");
  console.log("PASS a silent board after refresh reconnects automatically");
}

async function shortLinkCreation(browser, admin, alice) {
  const role = "Link creator";
  await adminChange(admin, { op: "role", role, act: "url.create" });
  await adminChange(admin, { op: "assign", id: alice, role });
  const p = await browser.newPage({ baseURL, viewport: { width: 390, height: 844 } });
  p.setDefaultTimeout(7500);
  // Keep the test clipboard inside the disposable page.
  await p.addInitScript(() => {
    Object.defineProperty(navigator, "clipboard", {
      value: { writeText: async text => { window.copiedLink = text; } },
    });
  });
  await p.goto("/url");
  assert.equal(await login(p, "alice"), alice);
  const target = p.getByPlaceholder("https://example.com", { exact: true });
  const result = p.getByRole("textbox", { name: "Short link", exact: true });
  await target.fill("https://example.test/receipt");
  const created = p.waitForResponse(r => new URL(r.url()).pathname === "/api/url" && r.request().method() === "POST");
  await button(p, "Create link").click();
  const response = await created;
  assert.equal(response.status(), 201);
  const { id, shortCode } = await response.json();
  assert.ok(shortCode);
  await visible(p, "Short link created.");
  assert.equal(await result.inputValue(), "https://u.jst.dev/" + shortCode);
  await button(p, "Copy short link").press("Enter");
  await visible(p, "Copied ✓");
  assert.equal(await p.evaluate(() => window.copiedLink), await result.inputValue());
  assert.equal(await p.getByRole("heading", { name: "Short links", level: 3 }).count(), 0);
  assert.equal(await p.getByTitle("Click to copy short URL").count(), 0);
  await call(p, "/api/url/" + id, {}, 403);
  await p.setViewportSize({ width: 1280, height: 900 });
  assert.equal(await result.inputValue(), "https://u.jst.dev/" + shortCode);
  await p.locator("nav button").first().click();
  await button(p, "Sign out").click();
  await visible(p, "Sign in to create and manage short links here.");
  await login(p, "alice");
  await target.waitFor();
  await result.waitFor({ state: "detached" });
  await p.close();
  console.log("PASS create-only short link receipt, keyboard copy, no list or detail access, cleared on logout");

  const reader = await admin.newPage();
  reader.setDefaultTimeout(7500);
  let update;
  await reader.routeWebSocket(url => url.pathname === "/ws", socket => {
    socket.connectToServer();
    update = data => socket.send(JSON.stringify({ op: "kv_msg", target: "url_short", data }));
  });
  await reader.goto("/url");
  const suspend = button(reader, "Suspend " + shortCode);
  await suspend.waitFor();
  await reader.getByText("https://example.test/receipt", { exact: false }).first().click();
  await button(reader, "Delete").waitFor();
  update({ op: "error", rev: 0, error: "private upstream error" });
  await visible(reader, "Live updates stopped.");
  await absent(reader, "private upstream error");
  await button(reader, "Copy link").waitFor();
  assert.equal(await suspend.count(), 0);
  assert.equal(await button(reader, "Delete").count(), 0);
  await reader.setViewportSize({ width: 390, height: 844 });
  await reader.getByRole("link", { name: "Link details" }).click();
  await visible(reader, "Live updates stopped.");
  assert.equal(await button(reader, "Delete link").count(), 0);
  assert.equal(await button(reader, "Update destination").count(), 0);
  update({ op: "in_sync", rev: 1 });
  await button(reader, "Delete link").waitFor();
  await button(reader, "Update destination").waitFor();
  await absent(reader, "Live updates stopped.");
  const beforeDelete = await reader.evaluate(() => history.length);
  await button(reader, "Delete link").click();
  await button(reader, "Delete").click();
  await reader.waitForURL(baseURL + "/url");
  assert.equal(await reader.evaluate(() => history.length), beforeDelete, "deleted details should be replaced");
  await reader.close();
  console.log("PASS cached links stay readable with a warning until the list and details recover");
}

// The isolated server has no Phos sidecar. Exercise the same native links,
// History API and popstate events as its embedded document.
async function dashboardNavigation(admin) {
  const page = await admin.newPage();
  page.setDefaultTimeout(7500);
  let loads = 0;
  await page.route("**/dashboard/frame*", route => {
    loads++;
    return route.fulfill({ contentType: "text/html", body: `
      <a href="/">Home</a><a href="/dashboard">Dashboard</a>
      <a href="/dashboard?sort=errors">Errors</a>
      <button onclick="history.pushState(null,'','/dashboard?sort=slowest')">Sort</button>
      <button onclick="history.pushState(null,'','/dashboard?sort=slowest&trace_id=abc')">Trace</button>
      <output></output>
      <script>
        const show = () => document.querySelector("output").textContent = location.search;
        addEventListener("popstate", show);
        show();
      </script>` });
  });
  const frame = page.frameLocator("iframe[data-phos]");
  const home = frame.getByRole("link", {name:"Home"});
  const length = () => page.evaluate(() => history.length);
  for (const path of ["/dashboard", "/debug"]) {
    await page.goto(path);
    await home.waitFor();
    const count = await length();
    const initial = loads;
    await frame.getByRole("link", {name:"Errors"}).click();
    await page.waitForURL(baseURL + path + "?sort=errors");
    await frame.getByText("?sort=errors", {exact:true}).waitFor();
    assert.equal(await length(), count);
    await frame.getByText("Sort", {exact:true}).click();
    const filtered = baseURL + path + "?sort=slowest";
    await page.waitForURL(filtered);
    assert.equal(await length(), count);
    await frame.getByText("Trace", {exact:true}).click();
    const trace = filtered + "&trace_id=abc";
    await page.waitForURL(trace);
    assert.equal(await length(), count + 1);
    await page.goBack();
    await frame.getByText("?sort=slowest", {exact:true}).waitFor();
    assert.equal(page.url(), filtered);
    await page.goForward();
    await frame.getByText("?sort=slowest&trace_id=abc", {exact:true}).waitFor();
    assert.equal(page.url(), trace);
    assert.equal(loads, initial);
    await page.reload();
    await frame.getByText("?sort=slowest&trace_id=abc", {exact:true}).waitFor();
    const document = await page.evaluate(() => performance.timeOrigin);
    if (path === "/dashboard") await home.click();
    else await home.press("Enter");
    await page.waitForURL(baseURL + "/");
    await page.locator("main").getByText("This was going to be a blog.").waitFor();
    assert.equal(await page.evaluate(() => performance.timeOrigin), document);
    assert.equal(page.frames().length, 1, "the site opened inside the Phos iframe");
    await page.goBack();
    await home.waitFor();
    assert.equal(page.url(), trace);
  }
  await page.close();
  console.log("PASS Phos and Debug navigation, filters, trace history and top-level Home");
}

// Check both hands. Model the pad and the part of the thumb below it
// as a 92px wide capsule angled toward either bottom corner.
async function assertGridThumbClear(page, element, contact) {
  const box = await element.boundingBox();
  const { width, height } = page.viewportSize();
  assert.ok(box && box.x >= 0 && box.y >= 0 && box.x + box.width <= width && box.y + box.height <= height);
  for (const side of [-1, 1]) {
    for (let d = 0; d <= 84; d += 4) {
      const x = contact.x + side * 0.56 * d;
      const y = contact.y + 0.83 * d;
      const dx = Math.max(0, box.x - x, x - box.x - box.width);
      const dy = Math.max(0, box.y - y, y - box.y - box.height);
      if (Math.hypot(dx, dy) < 46) assert.fail("Thumb covers " + await element.innerText());
    }
  }
}

// Both inputs resolve positions against the responsive field, never screen pixels.
async function gridGame(browser) {
  const path = "/games/grid";
  for (const mobile of [true, false]) {
    const viewport = mobile ? { width: 390, height: 844 } : { width: 1280, height: 800 };
    const page = await browser.newPage({ baseURL, viewport, isMobile: mobile, hasTouch: mobile });
    page.setDefaultTimeout(7500);
    const tray = button(page, "Drag a node onto the field");
    const end = button(page, "End turn");
    const junction = page.getByRole("button", { name: /^Teal junction 3/ });
    await page.goto(path);
    await button(page, "Play computer").waitFor();
    await page.reload();
    await button(page, "Local turns").click();
    await visible(page, "Teal’s turn");
    await tray.waitFor();
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    const box = await page.locator("#grid-field").boundingBox();
    const tool = await tray.boundingBox();
    const home = page.getByRole("button", { name: /^Teal core 1/ });
    assert.ok(mobile ? tool.y >= box.y + box.height : tool.x + tool.width <= box.x);
    async function pull(source, dest) {
      const area = await source.boundingBox();
      const start = { x: area.x + area.width / 2, y: area.y + area.height / 2 };
      if (mobile) {
        const session = await page.context().newCDPSession(page);
        const touch = (type, point) => session.send("Input.dispatchTouchEvent", { type, touchPoints: point ? [point] : [] });
        await touch("touchStart", start);
        await touch("touchMove", dest);
        await page.locator(".grid-ghost").waitFor();
        await touch("touchEnd");
        await session.detach();
      } else {
        await page.mouse.move(start.x, start.y);
        await page.mouse.down();
        await page.mouse.move(dest.x, dest.y, { steps: 6 });
        await page.locator(".grid-ghost").waitFor();
        await page.mouse.up();
      }
    }
    const at = (x, y) => mobile
      ? { x: box.x + box.width * y / 720, y: box.y + box.height * (1 - x / 960) }
      : { x: box.x + box.width * x / 960, y: box.y + box.height * y / 720 };
    const display = text => page.getByText(text, { exact: true }).waitFor();
    await display("4 / 4");
    const dest = at(278, 360);
    await pull(tray, dest);
    await junction.waitFor();
    const node = await junction.boundingBox();
    assert.ok(Math.abs(node.x + node.width / 2 - dest.x) < 2);
    assert.ok(Math.abs(node.y + node.height / 2 - dest.y) < 2);
    await visible(page, "assigned this turn.");
    await button(page, "Undo").click();
    await junction.waitFor({ state: "detached" });
    await pull(home, at(636, 150));
    await junction.waitFor();
    const placed = await junction.boundingBox();
    assert.ok(Math.abs(placed.x + placed.width / 2 - at(636, 150).x) < 2);
    assert.equal(await junction.getAttribute("aria-pressed"), "true");
    await visible(page, "4 assigned this turn.");
    await pull(home, at(636, 560));
    const other = page.getByRole("button", { name: /^Teal junction 4/ });
    await other.waitFor();
    await visible(page, "2 assigned this turn.");
    await junction.click();
    await visible(page, "2 assigned this turn.");
    await button(page, "Undo").click();
    await other.waitFor({ state: "detached" });
    await end.click();
    await display("Turn 2");
    const rival = page.getByRole("button", { name: /^Pink core 2/ });
    // The local view turns around for the other seat.
    await pull(rival, at(960 - 298, 720 - 141));
    await page.getByRole("button", { name: /^Pink junction 4/ }).waitFor();
    for (const n of [3, 4, 5]) {
      await end.click();
      await display("Turn " + n);
    }
    await display("3 / 4");
    const crossing = page.getByRole("button", { name: /^Crossing 1 · 1 energy cancelled/ });
    await crossing.click();
    await button(page, "Switch off").click();
    await visible(page, "Crossing inactive.");
    await button(page, "Undo").click();
    await display("3 / 4");
    for (const name of ["Conduits", "Flow", "Available"]) assert.equal(await button(page, name).count(), 0);
    await button(page, "Match menu").click();
    await button(page, "Restart game").click();
    await button(page, "Restart").press("Enter");
    await display("Turn 1");

    if (mobile) await rival.tap();
    else await rival.click();
    await visible(page, "Pink core · 60 HP");
    await rival.press("Enter");
    assert.equal(await rival.getAttribute("aria-pressed"),"true");
    await button(page,"Close selection").press("Enter");
    await tray.press("Enter");
    await page.locator(".grid-ghost").waitFor();
    await tray.press("ArrowDown");
    await tray.press("Enter");
    await junction.waitFor();

    await end.click();
    await visible(page, "Pink’s turn");
    const requests = [];
    page.on("request", r => requests.push(r.url()));
    await button(page, "Match menu").click();
    await page.getByRole("link", { name: "‹ Games" }).click();
    if (!mobile) {
      await page.locator("nav button").first().click();
      await login(page, "johan-st");
      assert.equal(page.url(), baseURL + "/games");
      requests.length = 0;
    }
    await page.getByRole("link", { name: /Play Grid/ }).press("Enter");
    await visible(page, "Pink’s turn");
    await page.goBack();
    await page.waitForURL(baseURL + "/games");
    await page.goForward();
    await visible(page, "Pink’s turn");
    assert.deepEqual(requests, []);
    assert.equal(await button(page, "Close menu").count(), 0);
    await end.click();
    await visible(page, "Turn 3");
    await display("4 / 4");
    await end.click();
    await visible(page, "Turn 4");
    await page.getByRole("button", { name: /^Teal junction 3 · 1\.\d+ available here · 5 HP/ }).waitFor();
    await end.click();
    await visible(page, "Turn 5");
    assert.equal(await junction.locator('circle[pathLength="200"]').count(), 0);
    if (mobile) {
      const session = await page.context().newCDPSession(page);
      const finger = (type, point) => session.send("Input.dispatchTouchEvent", { type, touchPoints: point ? [point] : [] });
      await page.setViewportSize({ width: 568, height: 320 });
      for (const source of [home, junction]) {
        const r = await source.boundingBox();
        const point = { x: r.x + r.width / 2, y: r.y + r.height / 2 };
        await finger("touchStart", point);
        // Slight thumb movement during the dwell must not start a build.
        await finger("touchMove", { x: point.x + 10, y: point.y + 4 });
        if (source === home) {
          const core = page.locator(".grid-readout").filter({ hasText: "Core output" });
          await core.waitFor();
          await assertGridThumbClear(page, core, point);
        } else {
          const choices = page.locator("[data-upgrade]");
          await choices.first().waitFor();
          assert.equal(await choices.count(), 3);
          for (const choice of await choices.all()) await assertGridThumbClear(page, choice, point);
        }
        await finger("touchCancel");
        await page.locator(".grid-readout, .grid-upgrades").first().waitFor({ state: "detached" });
        assert.equal(await page.locator(".grid-ghost").count(), 0);
      }
      await session.detach();
      await page.setViewportSize(viewport);
      await junction.tap();
    } else await junction.click();
    const upgrade = button(page, "Upgrade Output");
    assert.equal(await upgrade.count(), 0);
    await button(page, "Attack 3 ⚡").click();
    await page.getByRole("button", { name: /^Teal junction 3 .*Funding Attack/ }).waitFor();
    await button(page, "Undo").click();
    await junction.waitFor();
    const enemy = await rival.boundingBox();
    await pull(home, { x: enemy.x + enemy.width / 2, y: enemy.y + enemy.height / 2 });
    await page.locator(".grid-ghost").waitFor({ state: "detached" });
    await visible(page, "Conduits only connect your nodes.");
    if (mobile) await home.tap();
    else await home.click();
    await upgrade.click();
    await page.getByRole("button", { name: /^Teal core 1 · offline/ }).waitFor();
    await visible(page, "Core offline");
    await button(page, "Close selection").click();
    assert.ok(await tray.isDisabled());
    await home.press("Enter");
    await button(page, "Stop upgrade").waitFor();
    await end.click();
    await visible(page, "Turn 6");
    await page.getByRole("button", { name: /^Teal junction 3 · 0 available here/ }).waitFor();
    await end.click();
    await home.press("Enter");
    await button(page, "Stop upgrade").click();
    await button(page, "Close selection").click();
    await display("6.95 / 6.95");
    const target = await junction.boundingBox();
    await pull(home, { x: target.x + target.width / 2, y: target.y + target.height / 2 });
    await visible(page, "Already connected. Conduits widen automatically.");
    const line = page.getByRole("button", { name: /^Conduit 1–3 · capacity/ });
    const width = async () => Number((await line.getAttribute("aria-label")).match(/capacity ([\d.]+)/)[1]);
    const initial = await width();
    await line.click();
    await visible(page, "Push 6.95");
    await visible(page, "10% to capacity");
    await button(page, "Switch off").waitFor();
    assert.equal(await button(page, "Upgrade Capacity").count(), 0);
    await end.click();
    await display("Turn 8");
    await end.click();
    await display("Turn 9");
    assert.ok(await width() > initial, "an idle line should grow under push");
    await pull(junction, at(620, 150));
    await visible(page, "assigned this turn.");
    await button(page, "Undo").click();
    await junction.click();
    await button(page, "Store 2 ⚡").click();
    // The automatic feed pays for storage before it can fill it.
    for (let n=0; n<8; n++) await end.click();
    const bank = page.getByRole("button", { name: /^Teal junction 3 .*2 of 2 stored/ });
    await bank.waitFor();
    assert.equal(await bank.locator('circle[pathLength="200"]').count(), 1);
    await bank.click();
    await button(page, "Shield 2 ⚡").click();
    await end.click();
    await end.click();
    await page.getByRole("button", { name: /^Teal junction 3 .*Shield 200 .*2 of 2 stored/ }).click();
    await button(page, "Destroy").click();
    await button(page, "Destroy now").click();
    await page.getByRole("button", { name: /^Conduit/ }).waitFor({ state: "detached" });
    await button(page, "Undo").click();
    await page.getByRole("button", { name: /^Teal junction 3 .*Shield 200 .*2 of 2 stored/ }).waitFor();

    await button(page, "Match menu").click();
    await button(page, "Restart game").click();
    await button(page, "Restart").press("Enter");
    await visible(page, "Turn 1");
    await page.close();
  }
  console.log("PASS Grid universal capabilities, destruction, shared builds, unrestricted range, crossings, blackout, core upgrade, attack funding, flow, automatic widening, touch, mouse, keyboard, history, sign-in and restart");
}

async function gridLive(browser) {
  const page = await browser.newPage({ baseURL, viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });
  const errors = [];
  page.on("pageerror", error => errors.push(error.message));
  page.setDefaultTimeout(10000);
  try {
    await page.goto("/games/grid");
    await button(page, "Play computer").tap();
    await visible(page, "You play Teal");
    const field = await page.locator("#grid-field").boundingBox();
    const core = page.getByRole("button", { name: /^Teal core 1/ });
    const teal = page.getByRole("button", { name: /^Teal junction/ }).first();
    const pink = page.getByRole("button", { name: /^Pink (junction|shield)/ }).first();
    const area = await core.boundingBox();
    const session = await page.context().newCDPSession(page);
    const touch = (type, point) => session.send("Input.dispatchTouchEvent", { type, touchPoints: point ? [point] : [] });
    await touch("touchStart", { x: area.x + area.width / 2, y: area.y + area.height / 2 });
    await touch("touchMove", { x: field.x + field.width * 0.25, y: field.y + field.height * (1 - 114 / 960) });
    await page.locator(".grid-ghost").waitFor();
    // Hold the gesture while the computer places its first junction.
    await pink.waitFor();
    await visible(page, "⚡ / 8s");
    assert.equal(await page.getByRole("meter", { name: "Teal core health" }).getAttribute("aria-valuemax"), "60");
    assert.equal(await page.getByText(/^\d+:\d\d$/).count(), 0);
    await touch("touchEnd");
    await session.detach();
    await teal.waitFor();
    await button(page,"Attack 3 ⚡").waitFor();
    await page.getByRole("button",{name:/^Teal junction .*building/}).waitFor();
    await teal.tap();
    assert.equal(await teal.getAttribute("aria-pressed"), "true");
    assert.equal(await page.locator(".ui-radial").count(),0);
    for (const [width, height] of [[844, 390], [568, 320], [320, 568], [390, 844]]) {
      await page.setViewportSize({ width, height });
      const landscape = width > height;
      const arena = await page.locator("#grid-arena").boundingBox();
      const bounds = await page.locator("#grid-field").boundingBox();
      assert.equal(arena.width, width);
      assert.equal(arena.height, height);
      const n = await teal.boundingBox();
      const x = landscape ? 114 / 960 : 0.25;
      const y = landscape ? 0.25 : 1 - 114 / 960;
      assert.ok(Math.abs(n.x + n.width / 2 - bounds.x - bounds.width * x) < 3);
      assert.ok(Math.abs(n.y + n.height / 2 - bounds.y - bounds.height * y) < 3);
      const controls=page.getByRole("group",{name:"Grid actions"});
      const bar=await controls.boundingBox();
      assert.ok(bar.x>=0 && bar.x+bar.width<=width+1 && bar.y+bar.height<=height+1);
      assert.ok(await page.evaluate(() => document.documentElement.scrollHeight <= innerHeight && scrollY === 0));
    }
    await page.getByRole("button", { name: /^Teal junction .*Range 0 · Shield 0 · 0 of 0 stored/ }).waitFor();
    await button(page,"Link").waitFor();
    await page.waitForFunction(()=>[...document.querySelectorAll("button")].some(b=>b.innerText==="Link"&&!b.disabled));
    const hold=await page.context().newCDPSession(page);
    const finger=(type,p)=>hold.send("Input.dispatchTouchEvent",{type,touchPoints:p?[p]:[]});
    const center=async el=>{
      const r=await el.boundingBox();
      return {x:r.x+r.width/2,y:r.y+r.height/2};
    };
    const origin = await center(teal);
    await finger("touchStart",origin);
    const zone=which=>page.locator('[data-upgrade="hold_'+which+'"]');
    await zone("shield").waitFor();
    assert.equal(await page.locator(".grid-ghost").count(),0);
    for(const [which,stat] of [["shield",/Shield [1-9]/],["attack",/Range [1-9]/],["storage",/of 0\.[1-9]/]]){
      await assertGridThumbClear(page, zone(which), origin);
      const point = await center(zone(which));
      await finger("touchMove",point);
      await page.locator('[data-upgrade="hold_'+which+'"].is-active').waitFor();
      await page.getByRole("button",{name:new RegExp("^Teal junction .*"+stat.source)}).waitFor();
      const readout = page.locator(".grid-readout");
      await assertGridThumbClear(page, readout, point);
      assert.match(await readout.innerText(), new RegExp(which + " \\w+ [\\d.]+", "i"));
    }
    await finger("touchEnd");
    await hold.detach();
    await zone("shield").waitFor({state:"detached"});
    assert.equal(await page.locator(".grid-readout").count(), 0);
    const guard=page.getByRole("button",{name:/^Teal junction [0-9]+ · [0-9.]+ available.*Range [1-9].*Shield [1-9].*of 0\./});
    await guard.waitFor();
    const feed = page.getByRole("button", { name: /^Conduit 1–\d+ · capacity 1\.\d+ .*push 4 · overflow [1-9]/ });
    await feed.tap();
    await visible(page, "Push 4");
    await visible(page, "10% to capacity");
    const lineActions = page.getByRole("group", { name: "Grid actions" });
    assert.equal(await lineActions.getByRole("button").count(), 1);
    await button(lineActions, "Switch off").tap();
    await button(lineActions, "Switch on").tap();
    await pink.tap();
    await visible(page,"Pink node");
    assert.equal(await page.locator(".ui-radial").count(),0);
    await core.tap();
    await visible(page, "Boost +4 costs 6");
    await button(page, "Upgrade Output").tap();
    await visible(page, "Core offline");
    await visible(page, "Stop to supply the grid");
    await button(page, "Stop upgrade").waitFor();
    await page.reload();
    await visible(page, "You play Teal");
    await guard.waitFor();
    await pink.waitFor();
    await core.tap();
    await button(page, "Stop upgrade").tap();
    await button(page, "Upgrade Output").waitFor();
    await button(page, "Boost +4").tap();
    await visible(page,"Boost active");
    await page.getByRole("button", { name: /^Teal core 1 · 8.* per 8s/ }).waitFor({ timeout: 14000 });
    await button(page, "Match menu").tap();
    await button(page, "Resign match").tap();
    await button(page, "Resign").tap();
    await visible(page, "Pink wins");
    await button(page, "Play again").tap();
    await page.getByText("Pink wins", { exact: true }).waitFor({ state: "detached" });
    await visible(page, "You play Teal");
    assert.equal(await guard.count(), 0);
    await button(page, "Match menu").tap();
    await button(page, "Resign match").tap();
    await button(page, "Resign").tap();
    await button(page, "Back to setup").tap();
    assert.deepEqual(errors, []);
    console.log("PASS Grid full-screen rotation, hold and slide, independent capabilities, live touch, computer, power, upgrade, refresh and rematch");
    await gridPrivate(browser, page);
  } finally {
    await page.close();
  }
}

async function gridPrivate(browser, host) {
  const guest = await browser.newPage({ baseURL });
  const spectator = await browser.newPage({ baseURL });
  guest.setDefaultTimeout(12000);
  spectator.setDefaultTimeout(12000);
  try {
    await button(host, "Invite a friend").click();
    await visible(host, "Waiting for a player");
    const playerLink = await host.getByLabel("Player link", { exact: true }).inputValue();
    const watchLink = await host.getByLabel("Spectator link", { exact: true }).inputValue();
    await guest.goto(playerLink);
    await button(guest, "Join match").click();
    await visible(guest, "You play Pink");
    await visible(host, "You play Teal");
    await spectator.goto(watchLink);
    await button(spectator, "Watch match").click();
    await visible(spectator, "Spectating");
    assert.equal(await button(spectator, "Resign match").count(), 0);
    const field = await guest.locator("#grid-field").boundingBox();
    const core = await guest.getByRole("button", { name: /^Pink core 2/ }).boundingBox();
    await guest.mouse.move(core.x + core.width / 2, core.y + core.height / 2);
    await guest.mouse.down();
    await guest.mouse.move(field.x + field.width * 0.37, field.y + field.height / 2, { steps: 8 });
    // A snapshot that adds an enemy node must not reassign the button
    // currently holding Pink's pointer capture.
    await guest.locator(".grid-ghost").waitFor();
    const hostField = await host.locator("#grid-field").boundingBox();
    const teal = await host.getByRole("button", { name: /^Teal core 1/ }).boundingBox();
    await host.mouse.move(teal.x + teal.width / 2, teal.y + teal.height / 2);
    await host.mouse.down();
    await host.mouse.move(hostField.x + hostField.width / 2, hostField.y + hostField.height * 0.65, { steps: 6 });
    await host.mouse.up();
    await guest.getByRole("button", { name: /^Teal junction/ }).waitFor();
    await guest.mouse.up();
    const pink = page => page.getByRole("button", { name: /^Pink junction/ }).first();
    await Promise.all([host, spectator, guest].map(page => pink(page).waitFor()));
    const fit = guest.getByRole("group", {name:"Grid actions"});
    await button(fit,"Attack 3 ⚡").click();
    const planned = page => page.getByRole("button", { name: /^Pink junction .*Funding Attack/ });
    await Promise.all([host, spectator, guest].map(page => planned(page).waitFor()));
    await host.getByRole("button", {name: /^Pink junction .*building/}).waitFor();
    await guest.reload();
    await visible(guest, "You play Pink");
    await planned(guest).waitFor();
    await button(host, "Match menu").click();
    await button(host, "Resign match").click();
    await button(host, "Resign").click();
    await Promise.all([host, spectator, guest].map(page => visible(page, "Pink wins")));
    await button(host, "Play again").click();
    await visible(host, "Waiting for the other player.");
    await button(guest, "Play again").click();
    await host.getByText("Pink wins", { exact: true }).waitFor({ state: "detached" });
    await visible(host, "You play Teal");
    await visible(guest, "You play Pink");
    await visible(spectator, "Spectating");
    await button(guest, "Match menu").click();
    await button(guest, "Resign match").click();
    await button(guest, "Resign").click();
    await visible(host, "Teal wins");
    console.log("PASS Grid queued attack funding during construction, private match, spectator, Pink reconnect, synced order and rematch");
  } finally {
    await guest.close();
    await spectator.close();
  }
}

async function run(browser) {
  await gridGame(browser);
  await gridLive(browser);
  const admin = await browser.newContext({ baseURL });
  await registerMembers(browser, admin);
  await dashboardNavigation(admin);
  const shared = await browser.newContext({ baseURL });
  const lobby = await shared.newPage();
  const board = await shared.newPage();
  const guest = await browser.newPage({ baseURL, viewport: { width: 390, height: 844 } });
  const viewer = await browser.newPage({ baseURL });
  const errors = [];
  let revoked = false;
  let boardUpdates = 0;
  board.on("websocket", socket => {
    if (!new URL(socket.url()).pathname.endsWith("/live") || !socket.url().includes(api)) return;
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
  await guestOpponent.selectOption({ label: "Open challenge" });
  await button(guest, "Send challenge").waitFor();
  await post(guest, "session", {}, 204);
  await post(guest, "create", { side: "defenders" }, 403);
  await post(guest, "create", { side: "attackers", computer: true }, 403);
  for (const path of ["mine", "members", "members/live"]) await call(guest, api + path, {}, 401);
  console.log("PASS guest setup and private directory restrictions");

  const newHost = await browser.newPage({ baseURL });
  const guestContext = await browser.newContext({ baseURL });
  const newGuest = await guestContext.newPage();
  const spectators = await browser.newContext({ baseURL, viewport: { width: 390, height: 844 } });
  const spectator = await spectators.newPage();
  const linked = await spectators.newPage();
  for (const page of [newHost, newGuest, spectator, linked]) {
    page.setDefaultTimeout(7500);
    page.on("pageerror", e => errors.push(e.message));
  }
  const match=await create(newHost);
  await newGuest.goto(match.join);
  const release = await holdGuestLock(guestContext);
  const timeout = diagnostic(newGuest, "visitor_lock_timeout", "game");
  let guestJoins = 0;
  let sessions = 0;
  newGuest.on("request", r => {
    if (r.url().endsWith(match.id + "/join")) guestJoins++;
    if (r.url().endsWith(api + "session")) sessions++;
  });
  await button(newGuest,"Join game").click();
  await timeout;
  await visible(newGuest, "Another tab is setting up");
  assert.equal(guestJoins, 0);
  assert.equal(sessions, 0);
  assert.equal(newGuest.url(), match.join);
  await button(newGuest, "Try again").press("Enter");
  await release();
  await visible(newGuest,"Game log");
  assert.equal(guestJoins, 1);
  assert.equal(sessions, 1);
  assert.equal(newGuest.url(), match.room);
  await newHost.reload();
  await replayAcrossRematch(newHost, newGuest, spectator, linked, match);
  await spectators.close();
  await newHost.close();
  await guestContext.close();
  console.log("PASS guest lock timeout, keyboard retry, one private join and moves on reload");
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
  await memberJoinRecovery(browser, admin);
  await shortLinkCreation(browser, admin, alice);
}

(async () => {
  const browser = await chromium.launch({ channel: "chrome" });
  try {
    await run(browser);
  } finally {
    await browser.close();
  }
})().catch(err => { console.error(err); process.exitCode = 1; });
