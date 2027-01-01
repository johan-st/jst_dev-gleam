"""Recalculate the article tables from a directory of completed trial logs."""

import csv
import re
import statistics
import sys
from collections import Counter, defaultdict
from pathlib import Path

root = Path(sys.argv[1]) if len(sys.argv) > 1 else Path(__file__).with_name("results")


def read(name, n):
    with (root / f"{name}.csv").open(encoding="utf-8", newline="") as stream:
        rows = list(csv.DictReader(stream))
    assert len(rows) == n, (name, len(rows), n)
    return rows


def outcomes(rows, role=None):
    def outcome(r):
        if not r["winner"]:
            return r["end"]
        if role:
            return "win" if r[r["winner"]] == role else "loss"
        return r["winner"]
    keys = ("win", "loss") if role else ("defenders", "attackers")
    counts = Counter(map(outcome, rows))
    return tuple(counts[k] for k in (*keys, "repetition", "limit"))


def describe(label, rows, role=None):
    print(label, outcomes(rows, role), "median moves", statistics.median(int(r["plies"]) for r in rows))


print("Balance: defenders, attackers, repetitions, unfinished")
depths = {k: read(k, 4408) for k in ["d1", "d2", "d3", "extended"]}
rotation = str.maketrans("ABCDEFGHI123456789", "IHGFEDCBA987654321")
for group, games in depths.items():
    describe(group, games)
    print("  endings", dict(Counter(r["end"] for r in games)))
    by_line = {r["moves"][:9]: r["winner"] or r["end"] for r in games}
    pairs = Counter()
    for sequence, outcome in by_line.items():
        other = sequence.translate(rotation)
        if other > sequence:
            pairs[tuple(sorted([outcome, by_line[other]]))] += 1
    assert sum(pairs.values()) == 2204
    print("  opposing winners after rotation", pairs["attackers", "defenders"],
          "any change", sum(n for (a, b), n in pairs.items() if a != b))
timed = read("equal", 32)
describe("400 ms both", timed)
print("Depth two follow-up")
for limit in [120, 240, 360, 480, 600]:
    print(limit, dict(Counter(r["end"] if int(r["plies"]) <= limit else "limit" for r in depths["extended"])))

print("Time: longer clock W, L, repetition, unfinished")
matches = read("clocks", 192) + read("longclock", 64)
for a, b in [(4, 40), (40, 400), (4, 400), (400, 1600)]:
    short, long = f"{a}ms", f"{b}ms"
    games = [r for r in matches if {r["attackers"], r["defenders"]} == {short, long}]
    assert len(games) == 64
    describe(f"{long} vs {short}", games, long)
    pairs = defaultdict(list)
    for r in games:
        pairs[r["opening"]].append(r[r["winner"]] if r["winner"] else r["end"])
    assert len(pairs) == 32 and all(len(p) == 2 for p in pairs.values())
    print("  pairs", dict(Counter(tuple(sorted(p)) for p in pairs.values())))
    for side in ["defenders", "attackers"]:
        print("  as", side, outcomes([r for r in games if r[side] == long], long))

print("Difficulty: experimental W, L, repetition, unfinished")
choices = read("difficulty", 2048)
subset = {r["opening"] for r in choices}
describe("unmodified reference (by side)", [r for r in depths["d2"] if r["opening"] in subset])
for role in ["raw20", "guard20", "raw50", "guard50"]:
    games = [r for r in choices if role in (r["defenders"], r["attackers"])]
    assert len(games) == 512
    describe(role, games, role)
    print("  avoidable proposals, lottery turns", sum(int(r["avoidable"]) for r in games),
          sum(int(r["lottery"]) for r in games))
    for side in ["defenders", "attackers"]:
        print("  as", side, outcomes([r for r in games if r[side] == role], role))

print("Clock probe: budget, distribution of completed depths, median elapsed ms")
probe = defaultdict(list)
for line in (root / "probe.txt").read_text(encoding="utf-8-sig").splitlines():
    m = re.search(r"budget (\d+) elapsed_us (\d+) depth (\d+)", line)
    if m:
        budget, elapsed, depth = map(int, m.groups())
        probe[budget].append((depth, elapsed / 1000))
assert len(probe) == 3
for budget, trials in probe.items():
    assert len(trials) == 12
    print(budget, dict(Counter(d for d, t in trials)), round(statistics.median(t for d, t in trials), 3))

print("Benchmarks: median ns/op, B/op, allocs/op across seven runs")
checked = {}
for kind in ["list", "map"]:
    values = defaultdict(list)
    for line in (root / f"{kind}.txt").read_text(encoding="utf-8-sig").splitlines():
        if not line.startswith("BenchmarkArticle/"):
            continue
        name, _, *rest = line.split()
        metrics = {k: float(v) for v, k in zip(rest[::2], rest[1::2])}
        values[name].append(tuple(metrics[k] for k in ("ns/op", "B/op", "allocs/op")))
        if "/Search/" in name:
            invariant = (metrics["moves/op"], metrics["score"], next(k for k in metrics if k.startswith("best_")))
            assert checked.setdefault(name, invariant) == invariant
    assert len(values) == 6
    for name, samples in values.items():
        assert len(samples) == 7
        print(kind, name, tuple(map(statistics.median, zip(*samples))), *([checked[name]] if name in checked else []))
