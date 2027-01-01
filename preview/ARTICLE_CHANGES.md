# Article edits

Lines starting with − show the published wording. Lines starting with + show the preview wording.

## This here blog

````diff
--- Published
+++ Preview
@@ -1,19 +1,17 @@
 title = This here blog
 subtitle = ..or, why over-engineering is my favorite teacher
-leading = A simple server that translates markdown files into blog post (à la Hugo) became a distributed platform for content on the edge.
-author = test
-tags = ['test', 'test2']
-
-This article relates to...
-
-[NATS all the way down](/article/nats-all-the-way-down)
+leading = I wanted a little server that would take a Markdown file and give me a blog post. I’ve since managed to get rid of the Markdown.
+author = johan-st
+tags = ['djot', 'gleam', 'lustre', 'nats']

 ## Djot

-Djot as the markdown is something I chose because I found the package in the gleam std-lib. I might take some time to build it out as it is unfinished in it's current state.
+I came across a Djot parser for Gleam and wanted to try it. This paragraph goes through it. Lustre takes the result and puts it on your screen.

-## Nats
+## What happens when I publish?

-## Lustre
+Each server keeps a list of articles and listens for changes through NATS. If you have [Articles](/articles) open when I publish a post, the title turns up without you having to reload the page.

-## event-driven everything
+Given how often I publish, you may have to leave that tab open for a while.
+
+I wrote more about how I got here in [NATS all the way down](/article/nats-all-the-way-down).
````

## NATS all the way down

````diff
--- Published
+++ Preview
@@ -1,18 +1,20 @@
 title = NATS all the way down
-subtitle = ..or, how to replace your stack with one tool.
-leading = I've fallen in love several times these last few years since I started writing code for a living. A few highlights are Docker, Elm, functional programming, Go, simple and portable file formats, my son, markdown, gleam and now NATS. Each infatuation has taught me something important about a technology or about myself.
+subtitle = …or, how much of this site can I build with a message broker?
+leading = I've fallen in love several times these last few years since I started writing code for a living. A few highlights are Docker, Elm, functional programming, Go, simple and portable file formats, my son, Markdown, Gleam and now NATS. Each infatuation has taught me something important about a technology or about myself.
 author = johan-st
 tags = ['nats', 'go', 'gleam', 'synadia', 'oos', 'devops', 'event-driven', 'architecture', 'learn']

-## In the beginning..
+## In the beginning

 Just like many of my coding adventures the last few years, this one started with me reading the docs for some project I recently heard about. This time it was NATS. The more I read, the more I wanted to explore the patterns NATS and systems like it enable.

-I have always found event-driven architectures to be interesting. (An early go experiment of mine was an append only pub/sub server.) I never took the time to explore the pattern more thoroughly, until now.
+I have always found event-driven architectures to be interesting. (An early Go experiment of mine was an append-only pub/sub server.) I never took the time to explore the pattern more thoroughly, until now.

-## Tech Stack
+## Purpose

-This site is a living experiment in a few different technologies. They are chosen strictly for what I enjoy working with and learning with.
+I’m building a place for my tools, my notes and the jobs I want to automate. You’re reading the public bit. I picked Go and Gleam because I like writing them. Then I started wondering how much of the work NATS could do for me.
+
+## Tech stack

 ### Frontend

@@ -28,28 +30,22 @@

 ### Infrastructure

-Currently I deploy to fly.io. They turn any container into a server. They run on firecracker and scale to zero and can deploy to machines all over the world.
+Currently I deploy to Fly.io. They turn any container into a server. They run on Firecracker and scale to zero and can deploy to machines all over the world.

 [read more about Fly.io](https://fly.io)

 [read more about Firecracker](https://firecracker-microvm.github.io/)

-## Purpose
-
-This site and it's underlying architecture is part of an effort to build a personal platform of tools, documents, processing and automation. And a public facing blog.. A few things are falling into place and a lot more are still to come.
-
-Articles are one of the features that are aproaching usable..
-
 ## My take on event-driven systems.

 Event-driven systems have a few key concepts in common with some functional patterns. One very powerful pattern that I first picked up when learning Elm is to model state as a function of events.

-### Bare with me..
+### Bear with me

-Let us unpack the whole "state as the result of a function of events" thing. (there are a few excellent talks on this topic.. I'll have to find them and link them here..)
+Let’s look at a simple counter.

 ```elm
-type State = Int
+type alias State = Int

 type Event =
   | Increment
@@ -68,24 +64,20 @@

 This way we can quite easily implement things like time travel. Great Scott! We just choose a point in time and apply the events that occurred up to that point in time to the initial state.

-It also enables a few very powerfull patterns when it comes to migrations, upgrades, rollback, auditing, statistics, etc.
+December 2026 — I finally found a use for time travel. Twelve moves into a game of [Hnefatafl](/games/hnefatafl), open Game log and select move six. There’s the board exactly as it was then. Quite possibly the point where it all went wrong.
+
+It also enables a few very powerful patterns when it comes to migrations, upgrades, rollback, auditing, statistics, etc.

 ## What is NATS?

-NATS is a pub/sub system much in the same way as Kafka. It is written in go and is easily embeddable in go applications. It is a great way for me to be flexible about techologies and platforms when developing applications and modules.
+NATS is a messaging system written in Go. I can publish an event without knowing which parts of the site are interested in it.

 [read more about NATS](https://docs.nats.io/nats-concepts/what-is-nats)

 ### Embedded

-Embedding nats in a go application and using it as an in-process messaging system is a great way to ensure modularity and separation of concern. It also allows for easy splitting as the system grows.
-
-Architecting this way enables switching to an external nats server is as easy as passing a different connection to the modules.
+I can run a NATS server inside my Go application. When I want to run it separately, I pass the modules a different connection.

 ### What about performance?

-On my laptop the nats server is able to handle close to 2 million messages per second on loopback (localhost). In my bechmarking, inter-process messaging is able to handle about 3 times more than loopback.
-
-## More to come..
-
-This article is a work in progress. I will be itterating on it as I find time..
+When I tested NATS on my laptop, the server handled close to 2 million messages per second over loopback (localhost). With inter-process messaging, I measured about three times that throughput.
````
