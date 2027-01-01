# Proposed copy for jst.dev

**Start with Contact and the homepage.** Explain who gets a chat link and who gets the full message. Then show how a personal blog grew into a set of tools and a game of Viking chess.

[This here blog](https://jst.dev/article/distributed-blog) starts with a small Markdown server. In the “Purpose” section of [NATS all the way down](https://jst.dev/article/nats-all-the-way-down), Johan describes a personal platform for tools, documents and automation. Keep his first-person humor in the writing. Use direct instructions when someone has a decision to make.

## Home and About

### Home

Replace [the welcome text](https://github.com/johan-st/jst_dev-gleam/blob/f53c3d7b044f89df2dc07c69e190a004d3131eb0/jst_lustre/src/view/page/index.gleam#L12) about “technologies and topologies.” Drop the closing disclaimer about writing for personal reference. Give readers and players a way in.

> **This was going to be a blog.**
>
> It still is. You can also play Viking chess.
>
> I’m Johan. I build tools for myself here and write about what I learn. Sometimes I overengineer things for the fun of it.
>
> [Read NATS all the way down](https://jst.dev/article/nats-all-the-way-down) or [play Hnefatafl](https://jst.dev/games/hnefatafl).

### About

Replace [the generic bio](https://github.com/johan-st/jst_dev-gleam/blob/f53c3d7b044f89df2dc07c69e190a004d3131eb0/jst_lustre/src/view/page/about.gleam#L11) and “don’t be a creep.” Explain why following a question is rewarding and invite anyone to get in touch.

> **Hi, I’m Johan.**
>
> I can start out wondering how to get a new blog post to show up without refreshing the page and end up reading about distributed systems. Getting to follow a question all the way down the rabbit hole is one of the most rewarding parts of building this site.
>
> I’d like one place to keep my notes, build my own tools and automate the things I keep doing by hand. I’m building it here, mostly in Go and Gleam.
>
> If you find something useful or just want to get in touch, [ping me here](https://jst.dev/push-me).

### Browser and navigation

| Where | Current | Proposed |
| --- | --- | --- |
| [Public page title](https://github.com/johan-st/jst_dev-gleam/blob/f53c3d7b044f89df2dc07c69e190a004d3131eb0/server/web/static/index.html#L8) | 🚧 jst_lustre | jst.dev — Johan’s blog, tools and games |
| Page description | Missing from the public HTML | Johan writes about building jst.dev with Go, Gleam and NATS. Read the articles or play a game of Hnefatafl with a friend. |
| JavaScript disabled | “This is a lustre spa application.” | Turn on JavaScript and reload the page to use jst.dev. |
| [Site menu](https://github.com/johan-st/jst_dev-gleam/blob/f53c3d7b044f89df2dc07c69e190a004d3131eb0/jst_lustre/src/jst_lustre.gleam#L2655) | URLs, Push, Login, Logout | Short links, Contact, Sign in, Sign out |

Keep the existing routes. Match these labels in the mobile menu and sign-in dialog. Mirror the title and description in the [development HTML](https://github.com/johan-st/jst_dev-gleam/blob/f53c3d7b044f89df2dc07c69e190a004d3131eb0/jst_lustre/index.html#L10).

## Who gets the message or the link?

### Contact and chat

Rename [Push Me](https://jst.dev/push-me) to **Contact**. Keep **Chat** as the first tab. Rename **Push message** to **One-way message**. Add “Either way, I’ll get a push notification on my phone.” above the tabs.

**Chat** currently explains the link below the form. Say up front that [several people can join](https://github.com/johan-st/jst_dev-gleam/blob/f53c3d7b044f89df2dc07c69e190a004d3131eb0/CHAT_REQUEST_FEATURE.md#start-a-conversation).

> I’ll get a link to join the chat and reply here. Other signed-in members with the link can also join and read recent messages.
>
> **Name (optional)** — **Start chat**

When guests can send their first message, replace “No messages yet” with “You can send the first message now. Keep this site open for live replies.”

**One-way message** currently relies on “Write a message for the jst topic.” Explain [what the notification contains](https://github.com/johan-st/jst_dev-gleam/blob/f53c3d7b044f89df2dc07c69e190a004d3131eb0/server/web/routes.go#L1391) above the message field.

> I’ll see your message in the notification. If you’re signed in, I’ll see your username too. Choose Chat if you’d like a reply here.
>
> **Message** — **Send message**

Replace [“Delete for both”](https://github.com/johan-st/jst_dev-gleam/blob/f53c3d7b044f89df2dc07c69e190a004d3131eb0/jst_lustre/src/view/page/chat_room.gleam#L190) with **Delete for everyone** so it also fits groups. Ask “Delete this message for everyone in the chat?” or “Delete this message and its edit history?” Add “Existing quotes will keep their original text.” For files, use “Remove this file from the chat for everyone?”

### Games and invitations

Explain [who gets a seat and who can read game chat](https://github.com/johan-st/jst_dev-gleam/blob/f53c3d7b044f89df2dc07c69e190a004d3131eb0/server/games/hnefatafl/README.md#invite-a-player) before someone shares a link.

| Where | Change | Proposed copy |
| --- | --- | --- |
| Opponent | “Challenge jst” sounds like a match against Johan. | **Open challenge** — I’ll get a push notification with a challenge link. The first signed-in player to accept gets the seat. |
| Join game | Add the missing return step for guests. | To play across devices, sign in before joining. Playing as a guest? Bookmark the board once it opens and come back in this browser. |
| Share | Keep “Player link” for private games. Use “Challenge link” for open challenges. Add a note under “Spectator link.” | Spectators can watch and join the chat. They can see recent messages from earlier rounds too. |
| [Account invitation](https://github.com/johan-st/jst_dev-gleam/blob/f53c3d7b044f89df2dc07c69e190a004d3131eb0/server/access/README.md#resource-checks-and-public-access) | Keep “No email will be sent.” Explain why the link must stay private. | Copy this link now and send it privately. Anyone with the link and the invited email address can use it once within 24 hours. |

## The two published articles

Keep both titles, both URLs and the NATS opening. Slipping “my son” between file formats and Markdown is exactly the kind of aside that makes this sound like Johan.

### This here blog

Keep the subtitle. Replace the lead and three empty headings with the story they promise. Show [how the page renders](https://github.com/johan-st/jst_dev-gleam/blob/f53c3d7b044f89df2dc07c69e190a004d3131eb0/jst_lustre/src/utils/jot_to_lustre.gleam#L17) and [how posts arrive](https://github.com/johan-st/jst_dev-gleam/blob/f53c3d7b044f89df2dc07c69e190a004d3131eb0/server/web/WEBSOCKET_ARTICLES.md#live-articles).

> I wanted a little server that would take a Markdown file and give me a blog post. I’ve since managed to get rid of the Markdown.
>
> **Djot**
>
> I came across a Djot parser for Gleam and wanted to try it. This paragraph goes through it. Lustre takes the result and puts it on your screen.
>
> **What happens when I publish?**
>
> Each server keeps a list of articles and listens for changes through NATS. If you have [Articles](https://jst.dev/articles) open when I publish a post, the title turns up without you having to reload the page.
>
> Given how often I publish, you may have to leave that tab open for a while.
>
> I wrote more about how I got here in [NATS all the way down](https://jst.dev/article/nats-all-the-way-down).

The reviewed preview changes the byline from `test` to `johan-st` to match the other article. See the [full article edits](preview/ARTICLE_CHANGES.md).

### NATS all the way down

Change the subtitle from “how to replace your stack with one tool” to **“…or, how much of this site can I build with a message broker?”** Move “Purpose” above “Tech Stack” and cut the stale claim that articles are approaching usability.

> I’m building a place for my tools, my notes and the jobs I want to automate. You’re reading the public bit. I picked Go and Gleam because I like writing them. Then I started wondering how much of the work NATS could do for me.

Keep “Great Scott!” After the Elm example, add a dated note connecting time travel to [game replay](https://github.com/johan-st/jst_dev-gleam/blob/f53c3d7b044f89df2dc07c69e190a004d3131eb0/server/games/hnefatafl/README.md#game-panel). The date separates it from the 2025 post.

> **December 2026** — I finally found a use for time travel. Twelve moves into a game of [Hnefatafl](https://jst.dev/games/hnefatafl), open Game log and select move six. There’s the board exactly as it was then. Quite possibly the point where it all went wrong.

Cut “More to come” and the promise to find talks. Keep both throughput figures and identify them as results from my own laptop tests. Fix “Bare with me” → “Bear with me,” “powerfull” → “powerful” and “techologies” → “technologies.” Capitalize Go, Gleam and NATS consistently.

## Short links, accounts and articles

### Creating and deleting short links

The [web form](https://github.com/johan-st/jst_dev-gleam/blob/f53c3d7b044f89df2dc07c69e190a004d3131eb0/jst_lustre/src/jst_lustre.gleam#L3323) checks account permissions. Explain why signed-out visitors see no form. The [API accepts guest requests](https://github.com/johan-st/jst_dev-gleam/blob/f53c3d7b044f89df2dc07c69e190a004d3131eb0/server/access/README.md#resource-checks-and-public-access) separately.

| Current or missing state | Proposed copy |
| --- | --- |
| “URL Shortener” and “Create short URL” | **Short links** and **Create a short link** |
| No signed-out explanation | Sign in to create and manage short links here. **Sign in** |
| “Short code” with a disappearing hint | **Short code (optional)** — Enter `notes` for `u.jst.dev/notes`, or leave this blank to generate a code. |
| “Unable to create this link” for a duplicate code (409) | That code is taken. Try another or leave it blank. |
| Destination or code too long (413) | This link is too long. Shorten the destination or the code. |
| Other creation failures | Couldn’t create the link. Try again. |
| “This action cannot be undone.” | **Delete u.jst.dev/{code}?** This can’t be undone. Someone else could reuse this code to redirect anyone who follows the old link. |

Show “Deactivate the link to keep the code” only when the owner can deactivate it. The server [distinguishes the errors](https://github.com/johan-st/jst_dev-gleam/blob/f53c3d7b044f89df2dc07c69e190a004d3131eb0/server/web/routes.go#L916) and [releases deleted codes](https://github.com/johan-st/jst_dev-gleam/blob/f53c3d7b044f89df2dc07c69e190a004d3131eb0/server/urlShort/projection.go#L135). The prompt, errors and loading states need UI logic.

### Accounts and articles

| Where | Current | Proposed change |
| --- | --- | --- |
| [Profile](https://github.com/johan-st/jst_dev-gleam/blob/f53c3d7b044f89df2dc07c69e190a004d3131eb0/jst_lustre/src/jst_lustre.gleam#L2471) | Public account | **Show my username in chat and game invitation lists** — Turning this off keeps existing chats, games and shared links working. |
| Change password | Leave blank to keep your current password. | Remove this line. The separate password form requires all three fields. |
| [Notifications](https://github.com/johan-st/jst_dev-gleam/blob/f53c3d7b044f89df2dc07c69e190a004d3131eb0/server/ntfy/README.md#set-up-a-device) | Subscribe to this topic on ntfy.sh. | When off, show “Subscribe to this topic in the ntfy app on each device. Then select **Enable notifications** and **Send test** here.” Always show “Keep this topic secret. Anyone who knows it can read and send messages.” |
| [Roles](https://github.com/johan-st/jst_dev-gleam/blob/f53c3d7b044f89df2dc07c69e190a004d3131eb0/server/access/README.md#how-it-works) | Manage adds tools for running the service. | Manage can extend an action to other people’s data. For example, it can let you disable anyone’s short links. |
| Article editor | Leading | **Introduction** — This appears in the article list and at the top of your post. |
| [Articles](https://github.com/johan-st/jst_dev-gleam/blob/f53c3d7b044f89df2dc07c69e190a004d3131eb0/jst_lustre/src/view/page/article_list.gleam#L49) | Catching up, In sync, No articles yet | Keep sync details in Debug. Show “Loading articles…” only on an empty first load. Reserve “No published articles yet” for a confirmed empty public list. |
| Missing article or page | Repeated claims that it doesn’t exist | **Article unavailable** — [Browse all articles](https://jst.dev/articles). For an unknown page, use **Page not found** — [Go home](https://jst.dev/). |

**Reviewed 31 December 2026.** Both posts came from the [public article list](https://jst.dev/api/article). The [live site](https://jst.dev/) and its public JavaScript matched the Chat and Games wording in [release v86, commit `f53c3d7`](https://github.com/johan-st/jst_dev-gleam/tree/f53c3d7b044f89df2dc07c69e190a004d3131eb0). These flows differ from local commit `67e697b`. Account-only states were reviewed in source.
