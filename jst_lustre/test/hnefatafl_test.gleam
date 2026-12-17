import games/board
import games/hnefatafl as game
import gleam/int
import gleam/option.{None, Some}
import gleam/string
import gleeunit/should
import lustre/element
import routes

fn snapshot(history: String) -> game.Msg {
  round_snapshot(history, 1, 1, "", 0)
}

fn round_snapshot(
  history: String,
  round: Int,
  active: Int,
  rematch: String,
  revision: Int,
) -> game.Msg {
  game.Snapshot(
    "{\"round\":"
    <> int.to_string(round)
    <> ",\"current_round\":"
    <> int.to_string(active)
    <> ",\"rematch\":\""
    <> rematch
    <> "\",\"rematch_version\":"
    <> int.to_string(revision)
    <> ",\"role\":\"defenders\",\"ready\":true,\"history\":["
    <> history
    <> "],\"legal\":[{\"from\":\"E3\",\"to\":\"D3\"}],\"invite\":\"\",\"watch\":\"\"}",
  )
}

const start = "{\"board\":\"opening\",\"turn\":\"defenders\",\"from\":\"\",\"to\":\"\",\"captures\":[],\"targets\":[],\"warning\":\"\",\"winner\":\"\",\"end\":\"\"}"

const moved = "{\"board\":\"second\",\"turn\":\"attackers\",\"from\":\"E3\",\"to\":\"D3\",\"captures\":[],\"targets\":[],\"warning\":\"\",\"winner\":\"\",\"end\":\"\"}"

fn send(model: game.Model, msg: game.Msg) -> game.Model {
  let #(next, _) = game.update(model, msg)
  next
}

pub fn rematch_test() {
  let game_one =
    start <> "," <> string.replace(moved, "\"end\":\"\"", "\"end\":\"escape\"")
  let opening = game.init("ABCD2345", None) |> send(snapshot(start))
  send(opening, game.Rematch("offer")).pending |> should.be_false
  let ended = send(opening, snapshot(game_one))
  let assert Some(room) = ended.room
  game.can_rematch(ended, room) |> should.be_true
  game.can_rematch(ended, game.Room(..room, role: "spectator"))
  |> should.be_false
  let pending = send(ended, game.Rematch("offer"))
  pending.pending |> should.be_true
  let offered = send(pending, round_snapshot(game_one, 1, 1, "sent", 1))
  offered.pending |> should.be_false
  let next = round_snapshot(start, 2, 2, "", 0)
  let live = send(offered, next)
  let assert Some(second) = live.room
  second.round |> should.equal(2)
  game.can_play(live, second) |> should.be_true
  live.motion |> should.equal(game.Still)

  // Someone in the replay stays there when the next game starts.
  let reviewing = offered |> send(game.Seek(0)) |> send(next)
  reviewing.cursor |> should.equal(Some(0))
  let replay = send(reviewing, round_snapshot(game_one, 1, 2, "", 0))
  let assert Some(past) = replay.room
  game.archived(past) |> should.be_true
  let end = send(replay, game.Seek(1))
  game.can_play(end, past) |> should.be_false
  game.can_rematch(end, past) |> should.be_false
  let returned = end |> send(game.Live) |> send(next)
  returned.room |> should.equal(live.room)
  returned.cursor |> should.equal(None)
}

pub fn replay_icons_test() {
  let position = "A........" <> "..K.....D"
  board.piece_at(position, "A1") |> should.equal("A")
  board.piece_at(position, "C2") |> should.equal("K")
  board.piece_at(position, "I2") |> should.equal("D")
}

pub fn motion_test() {
  let first = game.init("ABCD2345", None) |> send(snapshot(start))
  let one_move = snapshot(start <> "," <> moved)
  let live = first |> send(game.Square("E3")) |> send(game.Square("D3"))
  live.motion |> should.equal(game.Still)
  let confirmed = send(live, one_move)
  confirmed.motion |> should.equal(game.Forward("opening"))
  let back = send(confirmed, game.Seek(0))
  let assert game.Backward(move) = back.motion
  move.from |> should.equal("E3")
  move.to |> should.equal("D3")
  send(back, game.Live).motion |> should.equal(game.Forward("opening"))

  // A live update while reviewing must leave the visible board alone.
  let two_moves = snapshot(start <> "," <> moved <> "," <> start)
  let paused = send(back, two_moves)
  paused.motion |> should.equal(back.motion)
  send(paused, game.Live).motion |> should.equal(game.Still)
  send(first, two_moves).motion |> should.equal(game.Still)
  let reconnect = first |> send(game.Status("offline")) |> send(one_move)
  reconnect.motion |> should.equal(game.Still)
  send(confirmed, game.ToggleSound).sound |> should.equal(!confirmed.sound)
}

pub fn capture_animation_test() {
  let before =
    game.Frame(".AD......D........", "defenders", "", "", [], [], "", "", "")
  let after =
    game.Frame(
      "D.D...............",
      "attackers",
      "A2",
      "A1",
      ["B1"],
      [],
      "",
      "",
      "",
    )
  let model = game.init("ABCD2345", None)
  let forward = game.Model(..model, motion: game.Forward(before.board))
  let html = board.view(forward, after) |> element.to_string
  string.contains(html, "hf-slide") |> should.be_true
  string.contains(html, "hf-capture") |> should.be_true
  string.contains(html, "text-pink-400") |> should.be_true
  let reverse = game.Model(..model, motion: game.Backward(after))
  let undo = board.view(reverse, before) |> element.to_string
  string.contains(undo, "hf-restore") |> should.be_true
  string.contains(undo, "hf-capture") |> should.be_false
}

pub fn timeline_test() {
  let opening = game.init("ABCD2345", None) |> send(snapshot(start))
  let assert Some(room) = opening.room
  game.latest(room) |> should.equal(0)
  let chosen = send(opening, game.Square("E3"))
  chosen.selected |> should.equal("E3")
  let awaiting = send(chosen, game.Square("D3"))
  awaiting.pending |> should.be_true
  awaiting.room |> should.equal(opening.room)
  let reviewing =
    awaiting |> send(snapshot(start <> "," <> moved)) |> send(game.Seek(0))
  reviewing.cursor |> should.equal(Some(0))
  reviewing.pending |> should.be_false
  send(reviewing, game.Square("E3")).selected |> should.equal("")
  let next = reviewing |> send(snapshot(start <> "," <> moved <> "," <> start))
  let assert Some(updated) = next.room
  game.position(next, updated) |> should.equal(0)
  game.position(send(next, game.Live), updated) |> should.equal(2)
  game.can_play(send(next, game.Status("offline")), updated) |> should.be_false
}

pub fn navigation_test() {
  let room = routes.Hnefatafl("ABCD2345")
  room |> routes.to_uri |> routes.from_uri |> should.equal(room)
  routes.is_sub(routes.Games, room) |> should.be_true
  game.init("ABCD2345", Some("join=secret")).invited |> should.be_true
}
