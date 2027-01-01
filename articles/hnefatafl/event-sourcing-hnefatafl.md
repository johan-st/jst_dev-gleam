# Event sourcing a board game

What happens if I restart the server just as you make a move?

You move a piece and close the tab. The computer moves. I restart the part of the server that plays Hnefatafl. A few seconds later it gets the very same message that made it play the first time.

I wanted to know how many moves you’d find when you came back.

## What goes in the log

In [NATS all the way down](/article/nats-all-the-way-down) I used a counter to explain something I picked up when learning Elm. If you know where you started and what’s happened since, you can work out where you are.

A game of [Hnefatafl](/article/teaching-my-blog-to-play-hnefatafl) makes for a slightly more interesting example. Here’s the entire log of one of my test games, leaving out the contents of the messages.

```
1  GameCreated    Starting board
2  MoveAccepted   Your move
3  MoveAccepted   Computer's move
```

In a game against the computer both seats are filled when the room is created. That first event includes the starting board. Each accepted move includes the resulting board, any captures, whose turn it is and which escape routes the king has announced.

This is quite a lot to save if all you want to tell me is that you moved a piece from E3 to D3. On the other hand, the board fits in an 81-character string. If I change the rules or improve the AI next week I’d still like to see the game we actually played.

The Go service builds up a room by applying those events in order. The room also knows about spectators, invitations and rematches. That’s why I keep track of both a move number and a sequence number. If you invite me to watch, the room changes. The board stays put.

That distinction between the log and what you build from it is the part of [event sourcing](https://martinfowler.com/eaaDev/EventSourcing.html) I find useful here. The Gleam client can show you move six while the service is working on move twelve.

## Who tells the computer to play?

I could save your move and then put a job on a queue. That would give me two writes and a rather inconvenient place to stop the server between them.

Instead, the computer reads the game log.

Each room has its own subject in a NATS JetStream stream. The game servers share a durable consumer. A worker picks up an event, reads the current room and checks whether the computer has anything to do. It can spend [400 milliseconds thinking](/article/hnefatafl-400-milliseconds) without holding a lock on the room.

Once it’s done it has to acknowledge the message. If it disappears before doing that, [JetStream can deliver the message again](https://docs.nats.io/learn/jetstream/delivery-and-acknowledgment). I’ve set the wait to six seconds.

## Pulling the plug twice

I ran two temporary NATS servers locally, one for commands and one for storage. I played E3 to D3 and let a worker take delivery of event 2. Then I closed its connections without acknowledging the message and opened a fresh game service. I did this at two different points.

In the first test I stopped the worker before it saved a reply. When event 2 came round again, the latest event in the room was still number 2. The replacement worker played a move.

In the second test I let the worker save its reply first. The replacement got the very same event 2. This time the latest event was number 3. It had nothing to do.

This is the check in the worker, with the other reasons to skip a room left out.

```go
if item.Version != sequence {
    return nil
}
```

The message tells the worker which room to look at. The latest version of the room tells it whose turn it is.

I ran each test three times. All six redeliveries took between 6.001 and 6.005 seconds. Every log ended at event 3. The brokers stayed up throughout. This was a test of losing a worker.

There’s still time for the room to change while the computer is thinking. The service checks the round, move number, seat and move again before writing. The write itself includes the [last sequence number it expects for that room](https://docs.nats.io/reference/jetstream/api/headers/).

## One more event

My favourite case in the existing tests is the one where the computer comes back to find that somebody has joined as a spectator.

It’s the last event in the room. A new consumer starting with the latest event per room sees that one. If all the worker ever looked for was a move to reply to, it would go back to sleep.

There’s a rematch offer waiting. It accepts, swaps sides and makes the opening move.
