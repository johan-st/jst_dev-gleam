# How intelligent is 400 milliseconds?

I gave the same Go program four different clocks

The computer on this site gets 400 milliseconds to make a move. I gave its opponent a hundredth of that. The first thing I wanted to know was whether the one with four milliseconds could win a game.

It won three. All three times it had the king.

## What the clock buys

I can ask the [Hnefatafl](/article/teaching-my-blog-to-play-hnefatafl) engine to look one move ahead. If I have time left I can ask it to start over and look two moves ahead. Then three, four and so on. It remembers a useful move to try first, which [saves a surprising amount of work](/article/hnefatafl-search-tree).

Suppose the clock runs out somewhere in the fifth search. By then the computer may have spent most of its time on that search. It plays the move it picked in the fourth.

I timed the opening move twelve times at each of three settings, one search at a time. With four milliseconds the computer could see three moves ahead every time. At 40 it reached four moves on eleven attempts and three on the other. At 400 it got to five on every attempt.

All 36 searches picked E3 to F3.

## Playing both sides

I used the move chooser from the site and changed the time I passed to it. I picked 32 different openings at random from the 4,408 legal combinations of a first move and a reply. Both clocks got a go at each opening with each army.

The clocks mattered from move three onwards. Each row below is 64 games. Wins and losses are for the player with more time. A draw is a threefold repetition. Open means I stopped the game at move 120 while both sides could still play.

```
Milliseconds     W   L  Draw  Open
  40 vs   4     37  17     9     1
 400 vs  40     30   9    15    10
 400 vs   4     36   3    15    10
1600 vs 400     22  13    18    11
```

These are wall clock budgets per move. Even on its own the four millisecond search took a median of 4.33 milliseconds to stop. I ran eight games at a time on my development machine. The operating system, garbage collection and whatever else was running all got a say in how much work fitted into each turn. The time it takes to send the move to your browser is separate.

## The row I had to read twice

Take the first row. The computer with 40 milliseconds lost 17 times. In every one of those 17 openings the two computers swapped sides and the 40 millisecond player won the other game.

In other words, the king got out both times. You could have predicted the winner of all 34 of those games just by asking who had the king.

The 400 millisecond player did manage to win with both armies in 15 of its 32 pairs against the four millisecond player. Against the 40 millisecond player it managed that six times. That’s what got me interested in [how much of the result belongs to the rules](/article/is-hnefatafl-fair).

## Would I make you wait longer?

I tried quadrupling the time. The player with 1.6 seconds won more games than it lost, but it won both sides of just one pair. Its lead was nine wins with eleven games still open. I can’t even rule out a reversal if I let those games finish.

There’s a lovely example of how much work it takes to answer the more general question in Ernst Heinz’s [self-play experiment with Fritz 6](https://publications.csail.mit.edu/lcs/pubs/pdf/MIT-LCS-TM-608.pdf). He played 17,150 games of chess to study how much extra search was worth.

I’d keep the 400 milliseconds for now. I can see what I get for the jump from 40 to 400 on these openings. I’m less inclined to spend another 1.2 seconds of your time on every ordinary move for the last row.
