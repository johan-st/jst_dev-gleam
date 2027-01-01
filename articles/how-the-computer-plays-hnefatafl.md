# How the computer plays Hnefatafl

The first three moves

There are 56 ways to open a game of Hnefatafl on this site. When I let the computer look one move ahead it picked a move that gives away one of its eight defenders. Two moves ahead it saved the defender. Three moves ahead it found a use for him.

## A slightly more interesting example

In [NATS all the way down](/article/nats-all-the-way-down) I used a counter to explain something I picked up when learning Elm. Given an initial state and a series of events you can work out the current state of your application.

I’ve since added [Hnefatafl](/games/hnefatafl) to the site. I think it makes for a better example.

The first version had two human players. Most of the rules ended up in a Go package with a function that looks like this.

```go
func (g Game) Apply(move Move) (Game, error)
```

If the move is illegal you get an error. Otherwise you get a new game. You still have the old one.

That last bit turned out to be quite useful when I added a computer player. I can apply all 56 opening moves to the same game and end up with 56 games. I can then do the same thing with each of your possible replies.

## The first move

Here’s the starting position, pretty much as it appears in the Go code. The attackers are marked with an A, the defenders with a D and the king with a K.

```
  A B C D E F G H I
1 . . . A A A . . .
2 . . . . A . . . .
3 . . . . D . . . .
4 A . . . D . . . A
5 A A D D K D D A A
6 A . . . D . . . A
7 . . . . D . . . .
8 . . . . A . . . .
9 . . . A A A . . .
```

The defenders move first. They want to get the king to the edge of the board. The attackers want to surround him. Everybody moves horizontally or vertically and you capture a soldier by trapping him between two of your pieces.

At the moment the king can’t move. The evaluation function gives the defenders 18 points for each square he can move to. Move the defender directly above him one square to the right, from E4 to F4, and the king can move to E4. That’s as good a score as you can get on the first move.

Unfortunately it’s now your turn and you can move the attacker on the far left of that row all the way across to E4.

Have a look at column E. My defender on E3 is now between your attackers on E2 and E4. I lose 200 points for the defender and 40 for having an attacker next to the king. There go my 18 points as well.

## Let’s give you a turn

I printed the computer’s preferred opening move and its score after each of the first three searches. Each player gets to move one piece at a time, so at a depth of two I’ve moved once and you’ve replied.

```
Moves ahead    Move       Score
     1         E4 → F4      18
     2         E3 → G3       0
     3         E3 → F3      36
```

At two moves it gets the vulnerable defender out of the way first. Quite a few moves get the same score. What I found interesting was the difference between G3 and F3 when I let it look one move further.

In both cases you can advance the attacker from E2 to E3. If my defender went to G3 you’ve cut off the king’s way up the board. Moving my other defender out of the way still only gives the king one square.

If he went to F3 I can move another defender from D5 to D3. Your attacker is now between D3 and F3. I get to take him.

You’re better off leaving E3 empty. I can then move the defender on E4 to F4, the very move that got me into trouble to begin with. This time the king has two squares available to him. That’s where the 36 comes from.

I haven’t written any code to tell the computer that a piece is vulnerable. By the time the evaluation function gets to see this particular board the piece is gone. It just counts how many are left.

## How far ahead?

The computer keeps starting over, looking one move further ahead each time. This is called iterative deepening. I’ve given it 400 milliseconds per turn. If it runs out of time halfway through a search it still has an answer from the last one it finished.

I counted 4,408 ways to play the first two moves and 248,616 ways to play the first three. Including the 56 openings, that adds up to 253,080 calls to `Apply` if I try everything once. The first three searches combined took 5,918 calls.

Suppose I already have an opening where the worst you can do leaves me with a score of zero. I try E4 to F4 and find your reply worth −240. You have another 78 possible replies. I can skip every one I haven’t tried yet. Even if you have a better one I’ve already decided to play something else.

That’s the bit of alpha-beta pruning I find easiest to get my head around. The search applies the same reasoning on your turn, with the sign of the score reversed. This little trick lets me write the search for both players in one recursive function called `negamax`.

## Back to NATS

All this happens in memory. The computer returns a move. The game service checks that it’s still the computer’s turn in the same round, calls `Apply` once more and saves the result in JetStream. Your browser gets the new position over a WebSocket, just as it would if you were playing me.

If you open the game log in the Gleam client you can step backwards through the positions we saved. That was the time travel example I was trying to explain with the counter.

What I’d left out was how useful it is to be able to go forwards, change your mind and try something else.
