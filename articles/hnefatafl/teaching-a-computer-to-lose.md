# Teaching a computer to lose

Two experiments with an easier opponent in Hnefatafl

The king had an attacker on his left, one on his right and a third just below him. One of his own men was standing in the way of the fourth attacker. I asked the computer to make the game a little easier. It moved that man.

## What should easy mean?

If you’re learning [Hnefatafl](/article/teaching-my-blog-to-play-hnefatafl), I’d like you to have time to put a plan together. I’d also like you to be able to tell whether it worked. It’s difficult to tell when the other player walks away halfway through.

The [computer on the site](/games/hnefatafl) has one setting. These experiments ran locally. For a starting point I used a version that looks two moves ahead. It can see what you’ll do immediately after its move.

I tried letting it play a random legal move every now and then. I also tried giving it two instructions for those turns.

If you can win now, do it. Otherwise, if there’s a way to leave your opponent without an immediate win, choose at random from the moves that do that.

That’s all the advice it got. It could still give away a soldier, lose track of an escape route or walk into a trap that took two turns to spring.

## Back to that king

Here’s the middle of the board after ten moves in game 3872. The king is still on his throne. The computer has the defenders, marked D. In this game it tossed a coin on each turn to decide whether to think or play a random move.

```
      D E F
    3 A D D
    4 . D .
    5 A K A
    6 . A .
```

There’s a fourth attacker off to the right on I4. When the defender on E4 moved left, the attacker slid all the way across to E4. Game over on move twelve.

I played the same opening with the same random seed and the two extra instructions. The computer moved F3 to F4. The defender on E4 stayed put. Ten moves later the king escaped on G1.

That’s a particularly nice example. Most games were considerably messier.

## 2,048 games

I picked 256 opening sequences at random. When I let the ordinary two-move player take both sides, only eight games produced a winner in the first 120 moves. There were 56 draws and 192 games still going.

I played each opening twice per setting, swapping sides. The opponent always used the ordinary two-move search. I tried replacing the search on 20% and 50% of the experimental player’s turns. Those are probabilities. The coin gets tossed afresh on each turn.

These are the results from the experimental player’s point of view. A draw means the same position occurred three times. I stopped unfinished games after 120 individual moves.

```
                   W    L   Draw  Open
20%  Anywhere     29  182    48   253
20%  Two rules    32  139    48   293
50%  Anywhere     14  318     6   174
50%  Two rules    28  278     9   197
```

At 20% the computer lost 43 fewer games by move 120 with the two rules in place. It only picked up three extra wins. The other 40 turned up in that last column. I’d made it quite good at keeping a game going.

There’s another reason I’d hesitate to put a single Easy button on the site. At 50%, with the extra rules, the computer won 28 games as the defenders and none at all as the attackers. [Which side you play](/article/is-hnefatafl-fair) deserves a place in the experiment.

## What would I put in front of a player?

I’d start with a smaller set of candidates. [Stockfish does something along those lines](https://official-stockfish.github.io/docs/stockfish-wiki/Stockfish-FAQ.html) for chess. It gives some of the lower scoring moves among its leading candidates a chance of being picked.

There’s also an interesting difference between making a program weaker and getting it to make the sort of mistakes I make. The people behind [Maia](https://www.microsoft.com/en-us/research/publication/aligning-superhuman-ai-with-human-behavior-chess-as-a-model-system/) trained chess models on human games and measured how often they predicted a person’s move.

I’ve measured how often my program lost. To find out which opponent you’d enjoy playing I’d let you play both without telling you which was which, swap sides, and ask which one you wanted a rematch against.
