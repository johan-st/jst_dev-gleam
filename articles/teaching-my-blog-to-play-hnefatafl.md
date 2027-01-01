# Teaching my blog to play Hnefatafl

…or, where did the fellow on D2 come from?

I gave the computer the same board twice. The first time it moved the king two squares and won. The second time it moved him one square and left me with 69 legal replies. I’ve checked. I lose with all 69.

## Can the king get out?

If you fancy a game of [Hnefatafl](https://jst.dev/games/hnefatafl), you can send a friend a link. I’ve also tried writing the other player in Go.

In the version on this blog, eight defenders and a king start in the middle of a 9 × 9 board. Sixteen attackers surround them. The defenders move first and win by getting the king to the edge, anywhere outside the attackers’ camps. The attackers win by boxing him in on all four sides. Empty camp squares and the vacant throne can help box him in.

Everybody moves like a rook. You capture a soldier when your move traps him between two of your pieces. The king can help with that.

Here’s the board after eight moves in both games. It’s the defenders’ turn. They’re marked with an `o`, the attackers with an `x` and the king with a `K`.

```
  A B C D E F G H I
1 . . . x x x . . .
2 . . . x . . . . .
3 . x K . o . . x .
4 x . . . . o . . x
5 x . o o . o o . x
6 x . . . o . . . x
7 . . . . o . . . .
8 . . . . x . . . .
9 . . . x x x . . .
```

Can the king go straight up from C3 to C1?

That depends on where the fellow on D2 came from.

After each defender move the game announces the king’s open escape routes. _Raichi_ means one. _Tuichu_ means two or more. On his next turn the king can escape only along an announced route that’s still open.

In both games the king moved from C4 to C3. In the first, the attacker was on B2 at the time. The game announced `Raichi · C1`. The attacker then slid right across C2 to D2. The computer played `C3 → C1` and won.

In the second, the attacker was standing on C2 when the king arrived. By the time he stepped aside to D2, the game had already checked for exits. C1 was clear, but going there would be illegal.

So the computer played `C3 → C2`.

Have another look at the diagram. From C2 the king can go up to C1 or left to A2. _Tuichu_. I ran every legal reply through the game engine. One blocked the way up. Two blocked the way left. The other 66 left him spoilt for choice.

## What counts as the same position?

The third occurrence of a position is a draw. Here’s the Go type I use to count repetitions.

```go
type key struct {
    board   string
    turn    Side
    targets string
}
```

`targets` holds the announced escape squares. Leave it out and the two positions above count as the same one.

There’s a little optimisation here that I like. I only have to look as far back as the last capture. Nobody’s putting the piece back.

## What can you do in 400 milliseconds?

I backed up one move in the first game and let the computer play the attackers. Of 70 legal moves, only two prevented an immediate escape. It could occupy the exit with `D1 → C1` or block the path with `B2 → C2`.

It chose `B2 → C2`. I’d picked the right piece, moved it in the right direction and overshot by one square.

The AI tries moves using the same Go function that checks yours. Each call returns a new game and leaves the original alone. Rather handy when you want to try all 70.

First it looks one move ahead. Then it starts over and considers your best reply. Then it gets to reply to your reply. This is called iterative deepening. When its 400 milliseconds run out, it plays the best move from the last search it finished.

I use negamax. A good score for you is a bad score for me, so I can use the same code for both sides and flip the sign each turn.

Suppose I’ve found a move that keeps me in the game. Now I try `B2 → D2` and see that you can win immediately. How interested am I in your other replies? That’s the idea behind alpha-beta pruning.

## How much is an escape route worth?

When the search reaches its last move and the game is still going, I need a way to guess who’s ahead.

I value a defender at 200 points and an attacker at 100. That gives each army 1,600 points’ worth of soldiers to start with. The king earns 18 points per legal destination and loses points as the attackers close in.

With the attackers to move, one open, announced exit is worth 500 points to the defenders. Two or more are worth 4,000. If it’s the defenders’ turn and the king can escape, the search counts the win.

## I did manage to get NATS in here

I could save your move and then send a message asking the computer to play. If the server restarts between those two operations you’ll be waiting a while.

So the saved move is the message.

The Gleam and Lustre frontend shows your move straight away. The Go server checks it and writes it to the game’s log in [NATS](https://jst.dev/article/nats-all-the-way-down) JetStream. A worker reads that log and runs the search when it’s the computer’s turn.

The worker can take its time without locking the room. When it comes back with a move, the server checks that we’re still on the same turn in the same round and that the move is legal.

You can close the tab. I can restart the server. The worker can still pick up the turn. And since Game log replays the moves the computer actually made, I can improve the AI without it quietly winning last Tuesday’s game.

[Have a go](https://jst.dev/games/hnefatafl). Sign in and choose Computer to play either side.

I’ve finally found someone who’ll always agree to a rematch and let me try the other side.

I did have to hard-code that bit.
