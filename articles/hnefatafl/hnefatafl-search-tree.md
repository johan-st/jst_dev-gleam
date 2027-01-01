# How many moves into the future can we see?

Counting the games inside the first four moves of Hnefatafl

I counted how often the computer tried a move. Then I disabled one small piece of code that decides which move to try first. The computer still picked the same opening. Getting there took another 17 million calls.

## Counting everything

In [Hnefatafl](/article/teaching-my-blog-to-play-hnefatafl) the defenders move first. There are 56 legal moves on the starting board. After each of those moves I asked the rules package for all the attackers’ replies. Then I did the same for the defenders and once more for the attackers.

Here’s how many ways I found to get that far. One move means one player moving one piece.

```
Moves       Sequences
    1              56
    2           4,408
    3         248,616
    4      19,160,008
```

Two sequences can lead to the same board. I counted both. There were no wins in the first four moves.

The Go function that checks a move returns a new game and leaves the old one alone. That gives me a fairly straightforward way of counting. I can make the first move once and try all the replies on the game I got back.

Even sharing the beginnings of those sequences, I called `Apply` 19,413,088 times. The part that [keeps track of the game’s history](/article/hnefatafl-linked-list) gets quite a workout.

## A reply worth remembering

Say I move the defender directly above the king from E4 to F4. The king now has somewhere to go. The evaluation function gives me 18 points for that.

You can slide an attacker from A4 to E4. I’ve just vacated that square for you. Your other attacker on E2 helps you capture my defender on E3. I lose 200 points for the defender and 40 for having an attacker next to the king. The king can’t move any more either.

Here’s the bit of the tree I’m interested in. The scores are from the defenders’ point of view.

```
Start
  ├─ E3 → G3
  │    └─ worst reply for me      0
  ├─ E4 → F4
  │    ├─ A4 → E4              −240
  │    └─ 78 other replies        ?
  └─ 54 other first moves
```

If I already have an opening where I can guarantee a score of zero at this depth, that one reply is enough to put me off E4 to F4. You have 78 other replies. Finding an even better one for you won’t change my decision.

That’s the idea behind [alpha-beta pruning](https://www.sciencedirect.com/science/article/pii/0004370275900193). What I’d overlooked in that description is how much it matters whether I happen to try A4 to E4 first or last.

## Changing the order

The search keeps one preferred move for each distance from the starting position. If the move that worked well against one of my openings is also legal against the next one, it gets to go first.

```go
if i := slices.Index(moves, s.preferred[ply]); i > 0 {
    moves[0], moves[i] = moves[i], moves[0]
}
```

I ran the same search with and without that swap. Both versions use alpha-beta pruning. Both start at depth one and work their way up. These are the calls to `Apply` in each individual pass.

```
Depth    As listed   Best so far first
  1             56                 56
  2          1,142                595
  3         13,213              5,267
  4        212,768             64,763
  5     17,867,766            601,143
```

At depth four I could still afford to check the answer by searching everything. All three methods scored the opening at zero.

At depth five both pruned searches picked E3 to F3 and scored it at 54. The difference in work was nearly thirtyfold. That’s one starting position. A remembered reply can be quite useless on a different board.

There was one difference in the answers. At depth two the ordinary order picked E3 to F3 and the reordered search picked E3 to G3. Both scored zero. The code only replaces its favourite when it finds a strictly better score. I’d managed to change the computer’s mind by changing which of two equally good moves it saw first.

## How far does it get in a game?

The [computer you can play here](/games/hnefatafl) has a clock. It keeps the answer from the last pass it finished. On my machine, starting from the opening board, it completed the fifth pass in all twelve attempts with the usual 400 milliseconds. That’s three moves for the defenders and two for the attackers.

It also picked the very same opening with four milliseconds. I let the two play [64 games against each other](/article/hnefatafl-400-milliseconds).
