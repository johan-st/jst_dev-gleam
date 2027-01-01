// TestSessionBrowser uses the loopback fixture and its disposable account.
const assert = require("node:assert/strict");
const { chromium } = require("playwright-core");
const baseURL = process.argv[2];
assert.match(baseURL, /^http:\/\/127\.0\.0\.1:\d+$/);

(async () => {
  const browser = await chromium.launch({ channel: "chrome" });
  try {
    const context = await browser.newContext({ baseURL });
    const page = await context.newPage();
    page.setDefaultTimeout(7500);
    const auth = async () => (await context.cookies()).find(c => c.name === "jst_dev_who");
    const response = (method, url) => page.waitForResponse(
      r => r.url() === baseURL + url && r.request().method() === method
    );
    const button = name => page.getByRole("button", { name, exact: true }).first();
    const profile = page.locator("#username");

    async function verify(result) {
      assert.equal(result.status(), 200);
      const data = await result.json();
      const cookie = await auth();
      assert.ok(cookie && cookie.httpOnly && cookie.secure && cookie.sameSite === "Strict" && cookie.path === "/");
      assert.ok(Math.abs(cookie.expires - data.expiresAt) < 3);
      // The server and Node clocks keep real time while the page advances.
      assert.ok(Math.abs(cookie.expires - Date.now() / 1000 - 12 * 3600) < 20);
      return data;
    }

    await page.clock.install();
    await page.goto("/profile");
    await button("Sign in").click();
    await page.locator("#login-username-input").fill("johan-st");
    await page.locator("input[type=password]").fill("sample+1");
    const login = response("POST", "/api/auth");
    await page.keyboard.press("Enter");
    const initial = await verify(await login);
    assert.equal(await profile.inputValue(), "johan-st");
    console.log("PASS login on /profile with 12-hour Chrome cookie");

    await page.clock.fastForward(31 * 60 * 1000);
    assert.ok((await auth()).expires > (await page.evaluate(() => Date.now())) / 1000);
    assert.equal(await page.evaluate(async () => (await fetch("/api/auth")).status), 200);
    // Expiration timestamps have one-second precision on the server.
    await new Promise(resolve => setTimeout(resolve, 1100));
    const refresh = response("POST", "/api/auth/refresh");
    await page.clock.fastForward(330 * 60 * 1000);
    const next = await verify(await refresh);
    assert.equal(next.subject, initial.subject);
    assert.ok(next.expiresAt > initial.expiresAt);
    console.log("PASS automatic renewal at six hours with accelerated page clock");

    const check = response("GET", "/api/auth");
    await page.reload();
    assert.equal((await (await check).json()).expiresAt, next.expiresAt);
    assert.equal(await profile.inputValue(), "johan-st");
    await page.locator("nav button").first().click();
    const logout = response("GET", "/api/auth/logout");
    await button("Sign out").click();
    await (await logout).finished();
    assert.ok(!(await auth()));
    await page.reload();
    await button("Sign in").waitFor();
    assert.equal(await page.evaluate(async () =>
      (await fetch("/api/auth/refresh", { method: "POST" })).status), 401);
    console.log("PASS reload with renewed session, sign-out clears it and refresh is denied");
  } finally {
    await browser.close();
  }
})().catch(err => {
  console.error(err);
  process.exitCode = 1;
});
