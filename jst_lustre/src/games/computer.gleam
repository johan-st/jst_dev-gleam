//// Computer controls and recorded search results for Hnefatafl.

import gleam/dynamic/decode
import gleam/float
import gleam/int
import gleam/json
import gleam/result
import gleam/string

/// Text preserves partially edited number fields across unrelated renders.
pub type Settings {
  Settings(
    time: String,
    steps: String,
    depth: String,
    top: String,
    odds: String,
    coefficient: String,
    seed: String,
  )
}

pub type Field {
  Difficulty
  Time
  Steps
  Depth
  Top
  Odds
  Coefficient
  Seed
}

pub type Report {
  Report(
    ply: Int,
    steps: Int,
    elapsed_us: Int,
    depth: Int,
    rank: Int,
    candidates: Int,
    stop: String,
    settings: Settings,
  )
}

pub type Line {
  Line(number: Int, branch: Int, parent: Int, ply: Int)
}

/// The normal preset also applies to rooms created before tuning was available.
pub const normal = Settings("400", "0", "16", "1", "equal", "1", "1")

const easy = Settings("200", "1000", "2", "8", "equal", "1", "1")

const hard = Settings("2000", "0", "16", "1", "equal", "1", "1")

/// Presets change playing strength without replacing the player's seed.
pub fn difficulty(settings: Settings) -> String {
  case Settings(..settings, seed: "1") {
    value if value == normal -> "Normal"
    value if value == easy -> "Easy"
    value if value == hard -> "Hard"
    _ -> "Custom"
  }
}

/// Apply one change to the latest draft. Inactive controls keep valid values.
pub fn edit(s: Settings, field: Field, value: String) -> Settings {
  case field {
    Difficulty ->
      case value {
        "Easy" -> Settings(..easy, seed: s.seed)
        "Normal" -> Settings(..normal, seed: s.seed)
        "Hard" -> Settings(..hard, seed: s.seed)
        _ -> s
      }
    Time -> Settings(..s, time: value)
    Steps -> Settings(..s, steps: value)
    Depth -> Settings(..s, depth: value)
    Top -> Settings(..s, top: value)
    Odds -> Settings(..s, odds: value)
    Coefficient -> Settings(..s, coefficient: value)
    Seed -> Settings(..s, seed: value)
  }
}

fn bounded(
  label: String,
  raw: String,
  low: Int,
  high: Int,
) -> Result(Int, String) {
  case int.parse(raw) {
    Ok(value) if value >= low && value <= high -> Ok(value)
    _ ->
      Error(
        label
        <> " must be a whole number from "
        <> int.to_string(low)
        <> " to "
        <> int.to_string(high)
        <> ".",
      )
  }
}

fn coefficient(s: Settings) -> Result(Float, Nil) {
  let raw = case s.coefficient {
    "." <> fraction -> "0." <> fraction
    text -> text
  }
  float.parse(raw) |> result.or(result.map(int.parse(raw), int.to_float))
}

/// Describe relative weights without assuming the board has that many moves.
pub fn odds_hint(s: Settings) -> String {
  case s.odds, int.parse(s.top), coefficient(s) {
    _, Ok(1), _ -> "Top 1 always plays the highest-ranked move."
    "log", Ok(k), Ok(c) if k > 1 && k <= 100 && c >=. 0.1 && c <=. 10.0 -> {
      let assert Ok(log) = float.logarithm(int.to_float(k))
      let ratio = int.to_float(float.round({ 1.0 +. c *. log } *. 10.0)) /. 10.0
      "Rank 1 is "
      <> float.to_string(ratio)
      <> "× as likely as rank "
      <> int.to_string(k)
      <> "."
    }
    "log", _, _ -> "Higher coefficients favor the best moves."
    _, _, _ -> "Each of the top moves has the same chance."
  }
}

/// Validate the complete draft at submit time, including the combined budget.
pub fn encode(s: Settings) -> Result(json.Json, String) {
  use time <- result.try(bounded("Time", s.time, 0, 5000))
  use steps <- result.try(bounded("Steps", s.steps, 0, 10_000_000))
  use depth <- result.try(bounded("Depth", s.depth, 1, 16))
  use top <- result.try(bounded("Top moves", s.top, 1, 100))
  use seed <- result.try(bounded("Seed", s.seed, 0, 2_147_483_647))
  // Keep the user's odds and coefficient while typing a multi-digit top
  // count. A hidden, unfinished coefficient cannot block an unrelated save.
  let factor = case coefficient(s) {
    Ok(c) if c >=. 0.1 && c <=. 10.0 -> Ok(c)
    _ if top == 1 || s.odds == "equal" -> Ok(1.0)
    _ -> Error(Nil)
  }
  case time, steps, factor {
    0, 0, _ -> Error("Set a time limit, a step limit or both.")
    _, _, Ok(c) ->
      Ok(
        json.object([
          #("time_ms", json.int(time)),
          #("steps", json.int(steps)),
          #("depth", json.int(depth)),
          #("top", json.int(top)),
          #("odds", json.string(s.odds)),
          #("coefficient", json.float(c)),
          #("seed", json.int(seed)),
        ]),
      )
    _, _, _ -> Error("Use a coefficient from 0.1 to 10.")
  }
}

/// Numeric spellings like 2.50 and 2.5 produce the same server settings.
/// Avoid waiting for a change event on a save that would be a no-op.
pub fn changed(draft: Settings, saved: Settings) -> Bool {
  case draft == saved {
    True -> False
    False ->
      case encode(draft), encode(saved) {
        Ok(left), Ok(right) -> json.to_string(left) != json.to_string(right)
        _, _ -> True
      }
  }
}

/// Decode the room defaults or the exact settings saved with a turn.
pub fn settings_decoder() -> decode.Decoder(Settings) {
  let number = decode.map(decode.int, int.to_string)
  use time <- decode.field("time_ms", number)
  use steps <- decode.field("steps", number)
  use depth <- decode.field("depth", number)
  use top <- decode.field("top", number)
  use odds <- decode.field("odds", decode.string)
  use coefficient <- decode.field(
    "coefficient",
    decode.one_of(number, [decode.map(decode.float, float.to_string)]),
  )
  use seed <- decode.field("seed", number)
  decode.success(Settings(time, steps, depth, top, odds, coefficient, seed))
}

/// Directly index measured results by move number, including on a branch.
pub fn report_decoder() -> decode.Decoder(#(Int, Report)) {
  use ply <- decode.field("ply", decode.int)
  use steps <- decode.field("steps", decode.int)
  use elapsed <- decode.field("elapsed_us", decode.int)
  use depth <- decode.field("depth", decode.int)
  use rank <- decode.field("rank", decode.int)
  use count <- decode.field("candidates", decode.int)
  use stop <- decode.field("stop", decode.string)
  use settings <- decode.field("settings", settings_decoder())
  decode.success(#(
    ply,
    Report(ply, steps, elapsed, depth, rank, count, stop, settings),
  ))
}

/// A line has an immutable ID separate from its displayed rematch number.
pub fn line_decoder() -> decode.Decoder(Line) {
  use number <- decode.field("number", decode.int)
  use branch <- decode.field("branch", decode.int)
  use parent <- decode.field("parent", decode.int)
  use ply <- decode.field("ply", decode.int)
  decode.success(Line(number, branch, parent, ply))
}

/// Keep suffixes as integers so the tenth branch stays distinct from the first.
pub fn label(number: Int, branch: Int) -> String {
  case branch {
    0 -> "Round " <> int.to_string(number)
    _ -> "↳ Round " <> int.to_string(number) <> "." <> int.to_string(branch)
  }
}

/// Report actual search work, including any interrupted deeper pass.
pub fn summary(report: Report) -> String {
  let duration = case report.elapsed_us {
    0 -> "Below timer resolution"
    us if us < 1000 -> int.to_string(us) <> " µs"
    us -> int.to_string(us / 1000) <> " ms"
  }
  let steps = int.to_string(report.steps)
  let steps = case string.length(steps) {
    n if n > 6 ->
      string.drop_end(steps, 6)
      <> ","
      <> string.slice(steps, n - 6, 3)
      <> ","
      <> string.drop_start(steps, n - 3)
    n if n > 3 ->
      string.drop_end(steps, 3) <> "," <> string.drop_start(steps, n - 3)
    _ -> steps
  }
  duration
  <> " · "
  <> steps
  <> case report.steps {
    1 -> " step"
    _ -> " steps"
  }
}

/// Explain which limit or game condition ended the search.
pub fn detail(report: Report) -> String {
  let reason = case report.stop {
    "cap" -> "5 s limit reached"
    "time" -> "Time limit"
    "steps" -> "Step limit"
    "win" -> "Forced win"
    "win_found" -> "Winning line found, another move chosen"
    "loss" -> "Forced loss"
    "forced" -> "Forced line found"
    "only" -> "Only legal move"
    "depth" -> "Depth limit"
    _ -> ""
  }
  let depth = case report.depth, report.steps {
    0, 0 -> ""
    0, _ -> "Partial search · "
    n, _ -> "Depth " <> int.to_string(n) <> " · "
  }
  let pick = case report.candidates {
    1 -> ""
    _ ->
      " · Pick "
      <> int.to_string(report.rank)
      <> " of "
      <> int.to_string(report.candidates)
  }
  depth <> reason <> pick
}

/// Replace a timed cutoff with the recorded work, keeping all other dials.
pub fn repeat(report: Report) -> Settings {
  case report.steps {
    n if n > 0 && n <= 10_000_000 ->
      Settings(..report.settings, time: "0", steps: int.to_string(n))
    _ -> report.settings
  }
}
