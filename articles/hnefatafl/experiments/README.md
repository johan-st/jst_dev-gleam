# Hnefatafl experiments

Start with [Hnefatafl](../teaching-my-blog-to-play-hnefatafl.md). The offline reader in the series ZIP keeps the seven articles linked without a jst.dev session. Each article links its research sources where they are used.

Run `./articles/hnefatafl/reader.ps1` from the repository root with PowerShell 7.4+, Gleam, Erlang and Node. It checks the rendered sections, code blocks and links, then writes the reader and ZIP to `build/tafl-series/`.

The experiments used the rules and computer player in `server/games/hnefatafl` at commit `68247b69ad1a11bb971865bf06bcf4991c5fc6b3`. All games were generated locally. No player accounts, live matches or production message streams were used for the experiments.

## What to read

| Article | Records in [results](results/) |
|---|---|
| [How intelligent is 400 milliseconds?](../hnefatafl-400-milliseconds.md) | [Paired games](results/clocks.csv), [long clocks](results/longclock.csv) and [36 opening searches](results/probe.txt) |
| [Is Hnefatafl fair?](../is-hnefatafl-fair.md) | [Depth one](results/d1.csv), [two](results/d2.csv), [three](results/d3.csv), [continuations](results/extended.csv) and [equal clocks](results/equal.csv) |
| [Teaching a computer to lose](../teaching-a-computer-to-lose.md) | [All four variants](results/difficulty.csv), including opening 3872 |
| [Event sourcing a board game](../event-sourcing-hnefatafl.md) | [Six controlled redeliveries and related service tests](results/recovery.txt) |
| [When a linked list beats a hash map](../hnefatafl-linked-list.md) | [List](results/list.txt) and [map](results/map.txt) benchmarks, [observed history lengths](results/replay.txt) |
| [How many moves into the future can we see?](../hnefatafl-search-tree.md) | [Exhaustive count and ordered search](results/normal.txt), [ordinary move order](results/unordered.txt) |

## Check the numbers

The [calculated tables](results/summary.txt) and [replay log](results/replay.txt) are included. From this directory, Python 3.10 or later can recalculate the game results and benchmark medians with its standard library alone.

```powershell
python summary.py
```

In the jst_dev checkout, use PowerShell 7.4+, Git, tar and the Go 1.26 toolchain. The recovery tests also use the server’s dependencies, including the private Scion module. From this directory, these commands replay the archived games and run a fresh set of trials respectively.

```powershell
./run.ps1 -Suite check
./run.ps1 -Suite all
```

The runner exports the pinned commit to a fresh directory under `build`. Go test overlays supply the experiment code. The runner prints the new results directory at the start and leaves the archived records alone. To analyse new results, pass that directory to `python summary.py` as its sole argument after a full run. Individual suites include `tree`, `probe`, `history`, `recovery`, `d1`, `d2`, `d3`, `followup`, `difficulty`, `clocks`, `longclock` and `equal`. The follow-up uses the archived depth-two games if the invocation did not produce fresh ones.

## Game records

There are **15,560 games**. The three fixed-depth sweeps account for 13,224, the difficulty trials for 2,048, the four clock comparisons for 256 and the equal-clock sample for 32. The 3,298 longer games in the depth-two follow-up continue existing games. The extended file contains their full histories alongside the 1,110 games already decided at the first cutoff.

Each move is one turn by one player. A record begins with two prescribed moves, then the policies in the defenders and attackers columns take over. The opening ID is a zero-based index into the 4,408 legal sequences of two moves in engine order. Squares run from A1 at the upper left to I9 at the lower right. Each four-character move lists the origin followed by the destination.

The opening order uses the Go random seed `20270101`. The time trials use the first 32 sequences of that permutation and the difficulty trials use the first 256. Each comparison gives each policy a turn with each army. The equal-clock sample plays each opening once. The difficulty policies share a seed per opening and side. The two games can diverge after a different choice.

The `lottery` field counts turns selected for random play. The `avoidable` field counts first proposals that the two tactical rules could replace. The `def_us` and `att_us` fields measure cumulative elapsed microseconds in the timed chooser. A `limit` result is unfinished. Only `repetition` is a draw. The ordinary cutoff is move 120 and the extended cutoff is move 600.

[check_test.go](check_test.go) checks the schedule and opening of every game, replays all moves through the rules, verifies the recorded ending and checks each continuation against the original. It also checks the position used in the search example. See [the replay log](results/replay.txt) for the rotation examples, the position in the difficulty article and the overview’s row from opening 2337. Openings 788 and 4047 got one extra diagnostic move after announcing two routes on move 119. Both stayed classified as unfinished in the original tables.

## Limits of the experiments

* The fixed-depth runs weight every legal opening sequence equally. The results describe this player, its evaluation and how it settles ties. They cannot establish the advantage for human players or perfect play.
* The time trials used eight concurrent games for unequal clocks and four for equal clocks. Other work also ran on the machine. The opening probe ran separately, one search at a time. Timing, search depth and results can vary between runs. The search counts refer to moves tried, including different paths to the same board.
* The comparison used Go 1.26.0 on Windows amd64 and an Intel Core Ultra 7 155H. The benchmark used one Go scheduler processor, seven samples per case, 300 ms per benchmark target and alternating implementation order. The map clone and the shared list both reset history on capture. Search timings cover a single depth-two pass with fresh search state. The tree experiment reuses preferred moves across increasing depths, so the opening counts differ. The summary checks that both history implementations agreed on move, score and number of moves tried.
* The recovery experiment reopened the service on new connections before or after a reply was saved, withholding the acknowledgement in each case. Both local NATS servers stayed up. It tests recovery from loss of the worker while storage is available.
