# Hnefatafl

A game for two people, or one person and a little Go program

The defenders have 56 possible opening moves. The king has none. The first thing you have to do to get him out of trouble is persuade some of his own men to get out of the way.

## Getting the king out

I’ve added a board game to [this blog](/article/distributed-blog). You can [start a game of Hnefatafl](/games/hnefatafl) and send a friend a link. Neither of you needs an account. If you sign in you can also play against the computer.

Take the defenders for a moment. You have eight men and a king in the middle of a nine by nine board. I have sixteen men, divided between four camps along the edges. You move first.

All the pieces move like rooks, as far as you like along an empty row or column. Once my men leave their camp they can’t go back in. Once the king leaves his throne nobody can move onto it or cross it.

To take one of my men, finish a move that traps him between two of yours. You can use the king for this. To take your king I have to surround him on all four sides. The empty throne and empty camp squares help me do that.

Anyone who runs out of legal moves loses. You win as soon as the king reaches an edge outside my camps. There’s a small catch.

## You have to tell me where you’re going

Suppose you move a defender out of the way and there’s now a clear path from the king to the edge. The game announces the way out for you. You’ll see _Raichi_ in the game log.

I get a turn to do something about it. If the route is still open when you get the turn back, you can leave. If I’ve blocked it and accidentally opened up a different route, you have to announce that one before you can use it.

Now have a look at the seventh row of the board towards the end of a game I let the computer play against itself.

```
  A B C D E F G H I
7 . . . . . . . K .
```

The king has just moved to H7. He can go one square to the right or seven to the left. The game calls that _Tuichu_. I still only get to move one piece.

I went looking for games where the attackers had managed to get out of this predicament. I let the computer look three moves ahead and play both sides. Of the 4,408 games I tried, 841 featured a Tuichu. The king escaped on his very next turn in 839 of them.

I was quite keen to see what the attackers had come up with in the other two.

In both games the king announced Tuichu on move 119. I’d told the program to stop at 120. I gave it one more move and both kings got out.

If you’ve played before you may be wondering what happened to the corners. The [Swedish History Museum’s version](https://historiska.se/historien-om-sverige-spelpjaser-och-tarning/) has the king make for one of four corner squares. The one here is closer to [the Hnefatafl–Tablut rules described by Föreningen SVEG](https://svegviking.se/vikingar/hur/spel/regler). Which rules you pick makes quite a difference when you ask [whether the game is fair](/article/is-hnefatafl-fair).

## Writing the other player

The first version had two human players. That meant I already had a function that could take a game and a move and tell me what the resulting game would look like. It leaves the original game alone.

I could give it all 56 opening moves and get back 56 games. Then I could do the same for each of your replies. By the time we’d both moved twice there were [over 19 million ways the game could have started](/article/hnefatafl-search-tree).

Fortunately the computer can rule out a lot of moves as soon as it finds a good reply. When it reaches the limit of how far it can see, it gives the board a score. A defender is worth twice as much as an attacker. The king gets points for every square he can reach. If I leave you a way out on your next turn we can stop counting soldiers.

There’s also some bookkeeping to do. The third occurrence of a position is a draw. I’d been copying a Go map to keep count. Trying millions of moves gave me a good reason to [benchmark a linked list](/article/hnefatafl-linked-list).

The computer gets [400 milliseconds to pick a move](/article/hnefatafl-400-milliseconds). I tried giving it quite a bit more time. I also tried [teaching it to lose](/article/teaching-a-computer-to-lose). One of those experiments ended with the computer politely stepping aside so the opposing army could take its king.

## Your move

You can close the tab after you’ve made a move. The computer will still play. You can come back, step through the game log and see where you went wrong. If you’re curious about what happens when I restart the game service in the meantime, [I tried that too](/article/event-sourcing-hnefatafl).

At the end of the game you can ask for a rematch. We swap sides and the defenders open again.

I’d suggest playing both games. That gap you spent the first game trying to open is a lot easier to spot when you’re the one trying to close it.
