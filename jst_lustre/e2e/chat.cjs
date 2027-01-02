// Run against the disposable TestChatBrowser fixture only.
const assert = require("node:assert/strict");
const { chromium } = require("playwright-core");
const baseURL = process.argv[2];
assert.match(baseURL, /^http:\/\/127\.0\.0\.1:\d+$/);
const visible = (p, text) => p.getByText(text, {exact:true}).first().waitFor();
const button = (p, name) => p.getByRole("button", {name,exact:true});
const field = p => p.getByLabel("Message", {exact:true});
async function signInOnThread(page) {
  const thread = new URL(page.url());
  thread.hash = ""; // The invitation is consumed when the room opens.
  await button(page,"Sign in").first().click();
  await page.locator("#login-username-input").fill("johan-st");
  const password = page.locator("input[type=password]");
  await password.fill("sample+1");
  const signedIn = page.waitForResponse(r => r.url() === baseURL+"/api/auth" && r.request().method() === "POST");
  await password.press("Enter");
  assert.equal((await signedIn).status(),200);
  await page.waitForURL(thread.href);
}
const send = async (p, text) => {
  await field(p).fill(text);
  await field(p).press("Enter");
  await visible(p, text);
};
const fits = async p => assert.ok(await p.evaluate(() =>
  document.documentElement.scrollWidth <= innerWidth), "horizontal overflow at " + p.url());
async function checkSiteLayout(page) {
  const footer = page.getByRole("contentinfo");
  await footer.scrollIntoViewIfNeeded();
  const { build, version } = await page.evaluate(() => document.documentElement.dataset);
  assert.equal(await footer.getByTitle(build).textContent(), build.slice(0,7));
  await footer.getByText("Deployment " + version, {exact:true}).waitFor();
  const menu = button(page,"Site menu");
  assert.ok(await menu.evaluate(el => scrollY > 0 && el.closest("nav").getBoundingClientRect().top === 0));
  await menu.press("Enter");
  await page.locator("nav").getByRole("link",{name:"Debug",exact:true}).waitFor();
  await menu.press("Enter");
  const time = page.getByLabel("Time (ms)", {exact:true});
  assert.ok(await time.evaluate(el => {
    el.scrollIntoView({block:"start",behavior:"instant"});
    return el.getBoundingClientRect().top >= document.querySelector("nav").getBoundingClientRect().bottom;
  }), "sticky navigation covers the scroll target");
}
async function measure(page, name) {
  const size = await page.evaluate(() => {
    const log = document.querySelector('[role="log"]').getBoundingClientRect();
    const composer = document.querySelector('[aria-label="Message"]').getBoundingClientRect();
    return {width:innerWidth, height:innerHeight, page:document.documentElement.scrollHeight,
      log:log.height, start:log.top, end:log.bottom, messages:Math.round(100*log.height/innerHeight),
      bottom:composer.bottom};
  });
  assert.ok(size.page <= size.height, "room should scroll inside the log");
  assert.ok(size.messages >= (size.height < 500 ? 68 : 78), "messages should fill the viewport");
  assert.ok(size.start >= 0 && size.end < size.bottom && size.bottom <= size.height);
  console.log(name, JSON.stringify(size));
}
// A transparent panorama exceeds the dimension limit. A noisy JPEG exceeds
// the byte limit and carries a phone camera's EXIF orientation (90° clockwise).
async function selectPhoto(page, png) {
  const control = page.getByLabel("Attach a file",{exact:true}).filter({visible:true});
  return control.evaluate(async (picker,png) => {
    const canvas = document.createElement("canvas");
    canvas.width = png ? 4608 : 1280;
    canvas.height = png ? 144 : 768;
    const ctx = canvas.getContext("2d");
    if (png) {
      ctx.fillRect(100,0,500,canvas.height);
    } else {
      const pixels = ctx.createImageData(canvas.width,canvas.height);
      let n = 1;
      for (let i=0;i<pixels.data.length;i++) {
        n = Math.imul(n,1664525) + 1013904223;
        pixels.data[i] = i%4===3 ? 255 : n>>>24;
      }
      ctx.putImageData(pixels,0,0);
    }
    const type = png ? "image/png" : "image/jpeg";
    const blob = await new Promise(resolve=>canvas.toBlob(resolve,type,1));
    const rotate = Uint8Array.of(255,225,0,34,69,120,105,102,0,0,77,77,0,42,0,0,0,8,
      0,1,1,18,0,3,0,0,0,1,0,6,0,0,0,0,0,0);
    const parts = png ? [blob] : [blob.slice(0,2),rotate,blob.slice(2)];
    const file = new File(parts,png ? "wide.png" : "camera.jpg",{type});
    const transfer = new DataTransfer();
    transfer.items.add(file);
    picker.files = transfer.files;
    picker.dispatchEvent(new Event("change",{bubbles:true}));
    return file.size;
  },png);
}
async function run(browser) {
  const guest = await browser.newPage({baseURL,hasTouch:true,viewport:{width:375,height:780}});
  const host = await browser.newPage({baseURL,viewport:{width:1280,height:900}});
  for (const p of [guest,host]) {
    p.setDefaultTimeout(7500);
    p.on("pageerror", e => console.error(e));
    await p.goto("/ui-components");
    await visible(p,"Tabs and compact chat");
    await checkSiteLayout(p);
    const budget = p.getByLabel("Time (ms)", {exact:true});
    await budget.press("ArrowUp");
    assert.equal(await budget.inputValue(), "401");
    assert.ok(await p.getByLabel("Disabled limit").isDisabled());
    await p.getByLabel("Selected role").selectOption("User");
    await selectPhoto(p,true);
    const sample = p.getByAltText("Selected image",{exact:true});
    await sample.waitFor();
    assert.deepEqual(await sample.evaluate(async img=>{
      await img.decode();
      const ctx = document.createElement("canvas").getContext("2d");
      ctx.drawImage(img,0,0);
      return [img.naturalWidth,img.naturalHeight,ctx.getImageData(0,0,1,1).data[3]];
    }),[2048,64,0]);
    await fits(p);
    await button(p,"Send file").press("Enter");
    await sample.waitFor({state:"detached"});
    const required = p.locator("#sample-required");
    await p.locator("#sample-required-error").waitFor();
    assert.equal(await required.getAttribute("aria-describedby"),"sample-required-error");
    await required.press("a");
    await p.locator("#sample-required-error").waitFor({state:"detached"});
    await required.press("Backspace");
    await p.locator("#sample-required-error").waitFor();
    const privateTab=p.getByRole("tab",{name:"Private",exact:true});
    await privateTab.focus();
    await privateTab.press("ArrowRight");
    await p.getByLabel("Your name (optional)",{exact:true}).waitFor();
    assert.equal(p.url(), baseURL+"/ui-components?tab=request");
    await p.keyboard.press("ArrowLeft");
    await p.getByPlaceholder("Write a reply").waitFor();
    assert.equal(p.url(), baseURL+"/ui-components");
    await button(p,"Conversation options").press("Space");
    await p.getByRole("region",{name:"Conversation options"}).waitFor();
    await button(p,"Conversation options").press("Escape");
    await p.getByRole("region",{name:"Conversation options"}).waitFor({state:"detached"});
    await button(p,"Message actions").first().press("Enter");
    await button(p,"Edit message").press("Enter");
    await p.getByRole("textbox",{name:"Edit message",exact:true}).press("Escape");
    await p.getByPlaceholder("Write a reply").waitFor();
    await fits(p);
  }
  await guest.goto("/push-me");
  const beforeTab=await guest.evaluate(()=>history.length);
  await guest.getByRole("tab",{name:"Chat",exact:true}).focus();
  await guest.keyboard.press("ArrowRight");
  await guest.waitForURL(baseURL+"/push-me?tab=push");
  assert.equal(await guest.evaluate(()=>history.length),beforeTab+1);
  await guest.reload();
  await guest.getByPlaceholder("Write a message").waitFor();
  await guest.getByPlaceholder("Write a message").fill("saved draft");
  await guest.goBack();
  await guest.getByLabel("Your name (optional)",{exact:true}).waitFor();
  assert.equal(guest.url(),baseURL+"/push-me");
  await guest.goForward();
  assert.equal(await guest.getByPlaceholder("Write a message").inputValue(),"saved draft");
  await guest.getByRole("tab",{name:"Chat",exact:true}).click();
  await fits(guest);
  await guest.getByLabel("Your name (optional)",{exact:true}).fill("Sam");
  await button(guest,"Start chat").click();
  await visible(guest,"You can send the first message now. Keep this site open for live replies.");
  await send(guest,"First message");
  await guest.setViewportSize({width:360,height:665});
  await measure(guest,"waiting");
  await guest.setViewportSize({width:375,height:780});
  await fits(guest);
  await field(guest).fill("a".repeat(4097));
  await visible(guest,"4097 / 4096 B");
  assert.ok(await button(guest,"Send").isDisabled());
  await field(guest).clear();
  assert.equal(await guest.getByText("0 / 4096 B").count(),0);
  await button(guest,"Conversation options").press("Enter");
  await button(guest,"Close chat").waitFor();
  await guest.getByLabel("Search loaded messages").press("Escape");
  await button(guest,"Close chat").waitFor({state:"detached"});
  assert.equal(await button(guest,"Conversation options").getAttribute("aria-expanded"),"false");
  const click=new URL(await (await host.request.get("/_test/click")).text());
  assert.match(click.hash,/^#join=/);
  await host.goto(click.pathname+click.hash);
  await visible(host,"Sign in required");
  assert.equal(await host.getByText("First message").count(),0);
  await signInOnThread(host);
  await visible(host,"First message");
  await fits(host);
  await guest.goto("/about");
  await send(host,"New reply");
  await visible(guest,"Chat · 1");
  await guest.reload();
  await guest.getByText("Chat · 1",{exact:true}).click();
  await visible(guest,"1 unread");
  await visible(guest,"New reply");
  await fits(guest);
  await guest.bringToFront();
  await guest.getByRole("link",{name:"Open chat"}).press("Enter");
  await visible(guest,"New reply");
  await guest.getByText("Chat · 1",{exact:true}).waitFor({state:"detached"});
  await guest.reload();
  await visible(guest,"New reply");
  assert.equal(await guest.getByText("Chat · 1",{exact:true}).count(),0);
  await field(guest).fill("a private draft");
  await guest.getByRole("link",{name:"All chats"}).click();
  await guest.waitForURL("**/chat");
  await visible(guest,"New reply");
  assert.equal(await guest.getByText("a private draft").count(),0);
  await guest.getByRole("link",{name:"Open chat"}).click();
  assert.equal(await field(guest).inputValue(),"a private draft");
  await button(guest,"Send").tap();
  await guest.waitForFunction(()=> document.activeElement?.getAttribute("aria-label")==="Message");
  await send(guest,"next message");
  await visible(host,"a private draft");
  await visible(host,"next message");
  await visible(guest,"johan-st");
  await field(guest).fill("one");
  await field(guest).press("Shift+Enter");
  await field(guest).pressSequentially("two");
  assert.equal(await field(guest).inputValue(),"one\ntwo");
  await field(guest).press("Enter");
  await visible(host,"one two");
  await host.bringToFront();
  await visible(guest,"Read");
  await fits(guest);
  await guest.bringToFront();
  const last = p => p.locator('[role="log"] [data-seq]').first();
  const actions = p => last(p).getByRole("button",{name:"Message actions"}).click();
  await field(guest).fill("a separate draft");
  const editor = guest.getByRole("textbox",{name:"Edit message",exact:true});
  const menu = last(guest).getByRole("button",{name:"Message actions"});
  // Dismissing before the queued focus effect runs must not orphan focus.
  for (let cycle=0; cycle<4; cycle++) {
    await menu.press("Enter");
    await button(guest,"Edit message").press("Escape");
    await guest.getByRole("group",{name:"Actions for this message"}).waitFor({state:"detached"});
    await guest.evaluate(()=>new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve))));
    assert.ok(await menu.evaluate(b=>document.activeElement===b));
  }
  await actions(guest);
  await button(guest,"Edit message").tap();
  await editor.waitFor();
  await guest.waitForFunction(()=>document.activeElement?.matches('textarea[aria-label="Edit message"]'));
  assert.equal(await field(guest).count(),0);
  assert.equal(await editor.inputValue(),"one\ntwo");
  assert.ok(await button(guest,"Save edit").isDisabled());
  await editor.fill("one\ntwo   ");
  assert.ok(await button(guest,"Save edit").isDisabled());
  await editor.press("Escape");
  assert.equal(await field(guest).inputValue(),"a separate draft");
  await actions(guest);
  await button(guest,"Edit message").click();
  await editor.fill("Updated message");
  await editor.press("Enter");
  await visible(host,"Updated message");
  assert.equal(await field(guest).inputValue(),"a separate draft");
  await field(guest).clear();
  console.log("PASS single editor, Escape, keyboard save and draft restoration");
  await button(host,"Show edit history").press("Enter");
  await visible(host,"one two");
  await actions(guest);
  await button(guest,"Edit message").click();
  await editor.fill("Final message");
  await button(guest,"Save edit").click();
  await visible(host,"Final message");
  assert.equal(await host.getByText("one two",{exact:true}).count(),0);
  await host.reload();
  await button(host,"Show edit history").click();
  await visible(host,"Updated message");
  await visible(host,"one two");
  await button(host,"Hide edit history").click();
  await actions(host);
  await button(host,"React 👍").click();
  await last(guest).getByText("👍",{exact:true}).waitFor();
  const picker = guest.getByLabel("Attach a file",{exact:true});
  const prepared = guest.getByRole("group",{name:"Selected file"});
  await field(guest).fill("preserve this draft");
  await picker.setInputFiles({name:"bad.jpg",mimeType:"image/jpeg",buffer:Buffer.from("invalid image")});
  await visible(guest,"Could not open this image. Choose a JPEG or PNG.");
  assert.equal(await button(guest,"Send file").count(),0);
  await prepared.press("Escape");
  assert.equal(await field(guest).inputValue(),"preserve this draft");
  await picker.setInputFiles({name:"too-big.pdf",mimeType:"application/pdf",buffer:Buffer.alloc(524289)});
  await visible(guest,"This file is too large. Choose a file up to 512 KiB.");
  await prepared.press("Escape");
  await selectPhoto(guest,true);
  await guest.getByAltText("Selected image").waitFor();
  await prepared.press("Escape");
  assert.equal(await field(guest).inputValue(),"preserve this draft");
  const notes = {name:"notes.txt",mimeType:"text/plain",buffer:Buffer.from("Only the participants can read this.")};
  await picker.setInputFiles(notes);
  await button(guest,"Cancel attachment").tap();
  assert.equal(await field(guest).inputValue(),"preserve this draft");
  const uploadURL = /\/api\/chat\/[^/]+\/file\?/;
  for (const [status,message] of [
    [400,"Choose a JPEG, PNG, PDF or plain text file with a short name."],
    [413,"This file is too large. Choose a file up to 512 KiB."],
    [403,"You can’t send files in this chat. Cancel to return to your draft."],
  ]) {
    await guest.route(uploadURL,route => route.fulfill({status,body:"Internal detail"}),{times:1});
    await picker.setInputFiles(notes);
    await button(guest,"Send file").click();
    await visible(prepared,message);
    assert.equal(await prepared.getByRole("alert").textContent(),message);
    assert.equal(await button(prepared,"Retry").count(),0);
    await prepared.press("Escape");
    assert.equal(await field(guest).inputValue(),"preserve this draft");
  }
  await picker.setInputFiles(notes);
  await prepared.waitFor();
  assert.equal(await field(guest).count(),0);
  assert.equal(await button(guest,"Send").count(),0);
  const uploads = [];
  let release;
  const gate = new Promise(resolve => { release = resolve; });
  await guest.route(uploadURL,async route => {
    uploads.push(new URL(route.request().url()).searchParams.get("id"));
    if (uploads.length === 1) return route.fulfill({status:429,body:"Slow down"});
    if (uploads.length === 2) return route.fulfill({status:503,body:"Unavailable"});
    await gate;
    return route.continue();
  });
  await button(guest,"Send file").click();
  await visible(prepared,"Too many uploads. Wait 30 seconds and try again.");
  await button(guest,"Retry").press("Enter");
  await visible(prepared,"Couldn’t send the file. Try again.");
  await button(guest,"Retry").press("Enter");
  await visible(guest,"Sending…");
  await prepared.press("Escape");
  assert.equal(await field(guest).count(),0);
  release();
  await visible(host,"Download");
  assert.equal(uploads.length,3);
  assert.ok(uploads[0] && uploads.every(id => id === uploads[0]));
  await guest.unroute(uploadURL);
  assert.equal(await field(guest).inputValue(),"preserve this draft");
  await field(guest).clear();
  console.log("PASS invalid image, cancel, delayed upload and retry preserve a single draft");
  const file = await host.getByRole("link",{name:"Download attachment notes.txt"}).getAttribute("href");
  const downloadAttachment = async (page, locator, filename, content) => {
    const currentURL = page.url();
    const history = await page.evaluate(() => window.history.length);
    const [result] = await Promise.all([
      page.waitForEvent("download"),
      locator.click().then(() => assert.equal(page.url(),currentURL,"download navigated away from chat")),
    ]);
    assert.equal(result.suggestedFilename(),filename);
    assert.deepEqual(await require("node:fs/promises").readFile(await result.path()),content);
    assert.equal(await page.evaluate(() => window.history.length),history);
    assert.equal(page.url(),currentURL);
  };
  await downloadAttachment(host,host.getByRole("link",{name:"Download attachment notes.txt"}),"notes.txt",Buffer.from("Only the participants can read this."));
  const response = await guest.request.get(file);
  assert.equal(response.status(),200);
  assert.equal(await response.text(),"Only the participants can read this.");
  const outsider = await browser.newContext({baseURL});
  assert.equal((await outsider.request.get(file)).status(),403);
  await outsider.close();
  await actions(guest);
  await button(guest,"Delete message").click();
  await button(guest,"Cancel message action").press("Escape");
  await menu.waitFor();
  await guest.getByRole("group",{name:"Actions for this message"}).waitFor({state:"detached"});
  await visible(host,"Download");
  await actions(guest);
  await button(guest,"Delete message").click();
  await button(guest,"Confirm delete").click();
  await host.getByRole("link",{name:"Download attachment notes.txt"}).waitFor({state:"detached"});
  await visible(guest,"Message deleted");
  await host.reload();
  await visible(host,"Message deleted");
  assert.equal(await last(host).getByRole("button").count(),0);
  assert.equal(await host.getByText("notes.txt").count(),0);
  console.log("PASS edit history, live invalidation and tombstones across reload");
  assert.equal((await guest.request.get(file)).status(),404);
  const picture = await guest.screenshot({clip:{x:0,y:0,width:150,height:200}});
  const longName = "Screenshot_" + "1234567890".repeat(7) + ".png";
  await guest.locator('input[type="file"]').setInputFiles({name:longName,mimeType:"image/png",buffer:picture});
  await guest.getByAltText("Selected image").waitFor();
  await guest.setViewportSize({width:320,height:430});
  await fits(guest);
  await button(guest,"Send file").click();
  await guest.setViewportSize({width:375,height:780});
  const thumb = guest.getByAltText(longName,{exact:true});
  await thumb.waitFor();
  await thumb.evaluate(img => img.decode());
  const [fullImage] = await Promise.all([guest.waitForEvent("popup"),thumb.tap()]);
  await fullImage.locator("img").evaluate(img => img.decode());
  assert.equal(await fullImage.locator("img").evaluate(img => img.naturalWidth),150);
  await fullImage.close();
  await downloadAttachment(guest,guest.getByRole("link",{name:"Download attachment "+longName}),longName,picture);
  const pictures = [];
  await guest.route(uploadURL, async route=>{
    pictures.push(route.request().url());
    if (pictures.length===1) return route.fulfill({status:503,body:"Unavailable"});
    return route.continue();
  });
  await guest.setViewportSize({width:320,height:430});
  await field(guest).fill("a caption draft");
  assert.ok(await selectPhoto(guest,false)>524288);
  const preview = guest.getByAltText("Selected image");
  await preview.waitFor();
  await prepared.getByText(/^Resized · /).waitFor();
  await fits(guest);
  const src = await preview.evaluate(async img=>{
    await img.decode();
    if (img.naturalHeight<=img.naturalWidth) throw new Error("Lost portrait orientation");
    return img.src;
  });
  const resized = Buffer.from(src.split(",")[1],"base64");
  assert.ok(resized.length>0 && resized.length<=524288);
  assert.equal(pictures.length,0);
  await button(guest,"Send file").tap();
  await button(guest,"Retry").press("Enter");
  const photoLink = host.getByRole("link",{name:"Download attachment camera.jpg"});
  await photoLink.waitFor();
  await guest.unroute(uploadURL);
  assert.equal(pictures.length,2);
  assert.equal(pictures[0],pictures[1]);
  await downloadAttachment(host,photoLink,"camera.jpg",resized);
  assert.equal(await field(guest).inputValue(),"a caption draft");
  await field(guest).clear();
  console.log("PASS local JPEG and transparent PNG resize, orientation, confirmed bytes, retry and draft");
  await guest.setViewportSize({width:360,height:665});
  await measure(guest,"narrow");
  await guest.setViewportSize({width:320,height:430});
  await measure(guest,"small");
  await fits(guest);
  const log = guest.getByRole("log");
  await log.evaluate(el => {el.scrollTop = -el.scrollHeight});
  const firstLine = guest.getByText("First message",{exact:true});
  await firstLine.waitFor();
  const reading = await firstLine.boundingBox();
  await host.bringToFront();
  await send(host,"A reply while reading");
  await visible(guest,"A reply while reading");
  assert.ok(Math.abs((await firstLine.boundingBox()).y - reading.y) <= 2,"reader lost their place");
  await guest.bringToFront();
  await send(guest,"Back to the conversation");
  await guest.waitForFunction(()=>Math.abs(document.querySelector('[role="log"]').scrollTop) < 2);
  console.log("PASS incoming replies preserve reading position, own sends return to newest");
  await measure(host,"wide");
  await guest.setViewportSize({width:375,height:780});
  await fits(guest);
  console.log("PASS text and image downloads from the thread preserve route, history, file name and bytes");
  await button(guest,"Conversation options").click();
  await button(guest,"Mute").click();
  await button(guest,"Unmute").waitFor();
  await button(guest,"Archive").click();
  await button(guest,"Restore").waitFor();
  await fits(guest);
  await button(host,"Conversation options").click();
  await button(host,"Leave chat").click();
  await host.waitForURL("**/chat");
  await visible(guest,"Waiting for a reply");
  const imageURL = await thumb.getAttribute("src");
  assert.equal((await host.request.get(imageURL)).status(),403);
  assert.equal(await host.getByText("Final message").count(),0);
  const second = await browser.newPage({baseURL});
  second.setDefaultTimeout(7500);
  await second.goto("/push-me");
  await second.getByLabel("Your name (optional)",{exact:true}).fill("Jamie");
  await button(second,"Start chat").click();
  await send(second,"Keep after login");
  await button(second,"Site menu").click();
  await signInOnThread(second);
  await button(second,"Move chat to my account").waitFor();
  assert.equal(await second.getByText("Keep after login").count(),0);
  await button(second,"Move chat to my account").click();
  await visible(second,"Keep after login");
  await second.reload();
  await visible(second,"Keep after login");
  console.log("PASS guest claim and responder departure");
  console.log("PASS edits, reactions, attachment authorization and deletion, mute, archive");
  console.log("PASS private inbox, claim, keyboard, narrow and wide layouts, read across reload");
}
(async () => {
  const browser = await chromium.launch({channel:"chrome"});
  try { await run(browser); } finally { await browser.close(); }
})().catch(err => {console.error(err);process.exitCode=1;});
