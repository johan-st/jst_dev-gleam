# Is Hnefatafl fair?

I turned the board around and the other side won

The king escaped on move 19. I rotated the opening position half a turn, gave the same program the same amount of lookahead and started again. This time the attackers surrounded him on move 26.

I was trying to find out which side has the advantage in [Hnefatafl](/article/teaching-my-blog-to-play-hnefatafl). I ended up learning something about the order in which I visit the squares on a board.

## What counts as a fair test?

I like the way [Aage Nielsen measures balance in tafl games](https://aagenielsen.dk/tafl_balances.php). He counts pairs of games in which the same two players have played both ways round. If I beat you twice we’ve learnt a little about us. If we both win with the king there’s a reason to look at the rules.

I had one computer program and as many copies of it as I wanted. There’s a problem with asking it to play itself a thousand times. Give it the same board and a fixed search depth and it’ll play the same game a thousand times.

So I played every legal first move and every legal reply. That gave me 4,408 starting sequences, including some fairly dreadful moves. I let the computer take over from move three and play both sides. I did this three times, changing how far ahead it could see.

```
Ahead   King   Army  Draw   Open
  1    3,010     60  1,332     6
  2      153     36    921  3,298
  3    3,101    339    562    406
```

King means the defenders won. Army means the attackers won. A draw means the same position occurred three times, including the turn and announced escape squares. I stopped at 120 individual moves. The games still running went in the last column.

## What on earth happened in the middle row?

At one move the computer can see a capture. At two it can also see you taking the piece back. At three it gets to make a plan that involves moving twice.

That’s a possible explanation for the change in behaviour. I could check one thing quite easily. Had I just stopped the second lot of games too soon?

I resumed all 3,298 unfinished games and let them run to move 600. Here’s the same row with the later results included.

```
Stop    King   Army  Draw   Open
 120     153     36    921  3,298
 600     287    275  2,428  1,418
```

The attackers picked up another 239 wins. The defenders added 134. I could make quite a case for the game being beautifully balanced by showing you the 287 and the 275 and leaving out the last two columns.

## Turning the board around

The rules are the same whichever edge of the board you’re sitting at. That gave me a way to check the player. I paired each opening with its half-turn rotation. Here’s the pair from the beginning of this article, with the computer looking three moves ahead.

```
              Game A    Game B
Defenders     D5 → D6   F5 → F4
Attackers     F1 → F3   D9 → D7
Computer      C5 → C4   G5 → G4
```

Rotate C5 to C4 through 180 degrees and you get G5 to G6. The computer went to G4 instead.

I went back and scored the two moves separately. G4 got 136 points. G6 got 136 points. The code keeps the first move when the scores are equal. Both times it moved towards the top of my screen.

Of the 2,204 pairs in that run, 207 produced a win for each side. That’s counting only outright reversals. A win turning into a draw didn’t count.

## Which side would I pick?

Against this particular three-move player I’d take the king. The defenders won just over 70% of all 4,408 games, even counting the unfinished ones in the denominator.

What about the computer you can actually play here? I gave both sides [400 milliseconds a move](/article/hnefatafl-400-milliseconds) and replayed 32 randomly chosen openings. The king got out 14 times. The attackers won three games. Eight ended in repetition and seven were still going at move 120.

I’m wary of giving you odds on your first game. Those openings give equal weight to a clever reply and a terrible one. The two sides have very different jobs, and I’ve written one [evaluation and search routine](/article/hnefatafl-search-tree) to do both. Turning the board round was enough to show me how much of my own player I was measuring.

If you’re playing a friend I’d borrow Nielsen’s approach. [Play a game](/games/hnefatafl), ask for a rematch and see who gets out the second time.
