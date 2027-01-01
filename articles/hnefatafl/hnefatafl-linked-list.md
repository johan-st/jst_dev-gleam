# When a linked list beats a hash map

The cost of changing my mind in Go

I replaced a map lookup that took 19 nanoseconds with a walk down a linked list that took 387. The computer picked its move in less than half the time.

## Have we been here before?

The third time we reach the same position in [Hnefatafl](/article/teaching-my-blog-to-play-hnefatafl) the game ends in a draw. I need to remember where the pieces are, whose turn it is and which escape squares the king has announced.

That gives me a perfectly good key for a Go map. The value is the number of times we’ve seen it.

When I wrote the two-player game the code looked like this.

```go
next := Game{Frame: f, seen: maps.Clone(g.seen)}
next.seen[f.key()]++
```

The interesting bit is [maps.Clone](https://pkg.go.dev/maps#Clone). If I try moving a man to F3 and then change my mind and try G3, the game on G3 needs to know everything that happened up to my turn. It has no business knowing I ever considered F3.

Copying the map once every time somebody moves a piece seems quite reasonable. Then I added a computer player and watched it [try over half a million moves](/article/hnefatafl-search-tree) to decide where to put the first one.

## Two games with one past

Imagine you and I have played 17 moves. I’m considering two replies. I can give each one its own record and point both records at move 17.

```
reply A ─┐
         ├─→ 17 → 16 → 15 → …
reply B ─┘
```

As long as I leave those records alone, I can keep all three games. Chris Okasaki calls this [persistence](https://www.cambridge.org/core/books/abs/purely-functional-data-structures/persistence/BEB36D6BF24898A7CA3A188DA5C35ED1). In Go the interesting part fits on one line.

```go
g.seen = &occurrence{key: f.key(), previous: g.seen}
```

I’ve lost the count. To find out whether the new position has occurred twice before, I have to follow the pointers and compare keys.

There’s a useful rule hiding in the game. A dead soldier stays dead. As soon as you take my first man there’s no point looking for a match among all those positions in which I still had eight. I start a new list. You can still step through the whole game in the [game log](/article/event-sourcing-hnefatafl).

## How long is the list?

I went back through the 4,408 games in the [three-move experiment](/article/is-hnefatafl-fair). Before each of the computer’s 241,680 turns I counted the entries it needed to keep. The longest list had 112 positions. The median was five.

I wanted to know what would happen if we went even longer without taking a piece. I used three boards from the Go benchmarks. The first is the starting position. The other two come from deliberately playing 17 and 128 moves without a capture.

For comparison I put the map back. I gave it the same trick of forgetting everything before a capture. Both versions passed the rules and AI tests.

First I asked whether the current position had occurred three times. I already had the key. Here’s the median time in nanoseconds.

```
Moves played      Map      List
           0     18.7       0.6
          17     19.8      65.6
         128     19.3     387.0
```

On the opening board there’s no previous entry to check. By the last row I’d be quite happy to have my map back.

## Now pick a move

I asked each version to search two moves ahead from each board. This time I measured the whole search in microseconds.

```
Moves played      Map      List
           0      317       241
          17      272       174
         128      467       178
```

Compare across a row. The three boards give the computer different amounts of work. On the last board both versions tried 190 moves, picked D3 to D4 and scored it at −92.

The map version allocated 2,535,632 bytes to make that decision. The list version allocated 55,872. All those quick lookups came with a small copying job every time I wanted to change my mind.

I used [Go’s benchmark loop](https://go.dev/blog/testing-b-loop) to leave the construction of the three games outside the timings. I ran each version seven times, alternating which went first, with Go 1.26 on an Intel Core Ultra 7 155H and `GOMAXPROCS=1`.

I could keep a single map for the search, add one to a count on the way down and subtract one on the way back. I haven’t timed that version. I’d also have to get the undo right when the clock runs out somewhere down the tree.

With the list I can forget about the entire game on F3. The game I want to try next is right where I left it.
