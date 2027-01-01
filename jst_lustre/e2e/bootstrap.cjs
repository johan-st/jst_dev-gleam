// Smoke-test a freshly bootstrapped disposable instance. Redirect checks count
// as visits in that instance. Never follow a short link to its destination.
const assert = require("node:assert/strict");
const { chromium } = require("playwright-core");
const [port, username, articleCount, linkCount] = process.argv.slice(2);
const password = process.env.JST_SEED_PASSWORD;
assert.match(port, /^\d{1,5}$/);
assert.ok(password && username && articleCount && linkCount);
const baseURL = "http://127.0.0.1:" + port;

(async () => {
  const browser = await chromium.launch({ channel: "chrome" });
  try {
    const context = await browser.newContext({ baseURL });
    const page = await context.newPage();
    page.setDefaultTimeout(7500);
    const errors = [];
    page.on("pageerror", e => errors.push(e.name));
    const api = path => page.evaluate(async route => {
      const response = await fetch(route);
      return response.ok ? response.json() : response.status;
    }, path);

    await page.goto("/profile");
    const published = (await api("/api/article")).articles;
    assert.equal(published.length, 2);
    assert.ok(published.every(a => a.published_at > 0));
    assert.equal(await api("/api/url"), 401);
    await page.getByRole("button", { name: "Sign in", exact: true }).first().click();
    await page.locator("#login-username-input").fill(username);
    await page.locator("input[type=password]").fill(password);
    await page.locator("input[type=password]").press("Enter");
    assert.equal(await page.locator("#username").inputValue(), username);
    await page.reload();
    await page.locator("#username").waitFor();
    const session = await api("/api/auth");
    assert.ok(session.subject);
    const posts = (await api("/api/article")).articles;
    const links = (await api("/api/url")).shortUrls ?? [];
    assert.equal(posts.length, Number(articleCount));
    assert.ok(posts.every(a => a.owner === session.subject && a.created_by === session.subject));
    assert.equal(links.length, Number(linkCount));
    assert.ok(links.every(link => link.createdBy === session.subject));
    assert.equal((await api("/admin/users/data")).People.length, 1);
    for (const link of links) {
      const response = await context.request.get("/u/" + encodeURIComponent(link.shortCode), { maxRedirects: 0 });
      if (link.isActive && !link.suspended) {
        assert.ok([301, 302, 307, 308].includes(response.status()));
        assert.ok(response.headers().location === link.targetUrl);
      } else {
        assert.ok(response.status() >= 400);
      }
    }
    await page.goto("/article/teaching-my-blog-to-play-hnefatafl");
    await page.locator("#article-title-teaching-my-blog-to-play-hnefatafl").waitFor();
    assert.deepEqual(errors, []);
    console.log("PASS login, reload, one admin, 2 public articles, %d drafts, %d link checks",
      posts.length - 2, links.length);
  } finally {
    await browser.close();
  }
})().catch(err => {
  // Avoid logging the contents of a private article or redirect.
  console.error(err.name, err.stack.split("\n").filter(line => line.includes("bootstrap.cjs")).join("\n"));
  process.exitCode = 1;
});
