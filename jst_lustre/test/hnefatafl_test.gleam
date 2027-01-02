import games/board
import games/computer as bot
import games/hnefatafl as game
import gleam/int
import gleam/json
import gleam/list
import gleam/option.{None, Some}
import gleam/string
import gleam/uri
import gleeunit/should
import lustre/element
import routes
import session
import view/page/hnefatafl as room_view

fn creator() -> session.Session {
  let assert Ok(auth) =
    json.parse(
      "{\"subject\":\"player\",\"expiresAt\":1900000000,\"permissions\":[\"hnefatafl.live\",\"hnefatafl.create\"]}",
      session.session_decoder(),
    )
  auth
}

pub fn guests_can_host_without_member_access_test() {
  let guest = game.init("", None)
  let render = fn(model) {
    room_view.view(model, routes.GameLog, fn(msg) { msg }, None, 0)
    |> element.to_string
  }
  game.allowed(guest, "create") |> should.be_false
  game.allowed(guest, "unknown") |> should.be_false
  game.can_invite(guest) |> should.be_false
  send(guest, game.Create).pending |> should.be_true
  string.contains(render(guest), "Open challenge") |> should.be_true
  string.contains(render(guest), "Create private game") |> should.be_true
  string.contains(render(guest), "value=\"computer\"") |> should.be_false
  send(guest, game.PickOpponent(game.Computer)) |> should.equal(guest)
  let stale = game.Model(..guest, opponent: game.Computer)
  send(stale, game.Create).pending |> should.be_false
  game.create_body(guest)
  |> json.to_string
  |> should.equal("{\"side\":\"defenders\",\"mode\":\"link\"}")
  let issuing = send(guest, game.PickOpponent(game.Challenge))
  string.contains(render(issuing), "Send challenge") |> should.be_true
  send(issuing, game.Create).pending |> should.be_true
  game.create_body(issuing)
  |> json.to_string
  |> should.equal("{\"side\":\"defenders\",\"mode\":\"challenge\"}")
  let challenge = game.init("ABCD2345", Some("challenge=token"))
  string.contains(render(challenge), "Sign in") |> should.be_true
  send(challenge, game.Join) |> should.equal(challenge)
  let invited = game.init("ABCD2345", Some("join=secret"))
  string.contains(render(invited), "Join game") |> should.be_true
  string.contains(render(invited), "New game") |> should.be_false
  let watch = game.init("ABCD2345", Some("watch=secret"))
  game.can_open(watch) |> should.be_true
  string.contains(render(watch), "Create private game") |> should.be_false
  let auth = creator()
  let member = game.Model(..guest, auth:)
  string.contains(render(member), "Create private game") |> should.be_true
  send(member, game.Create).pending |> should.be_true
  let host = game.Model(..invited, auth:)
  string.contains(render(host), "New game") |> should.be_false
  string.contains(render(host), "Room ABCD2345") |> should.be_true
  let playing =
    game.Model(..send(game.init("ABCD2345", None), snapshot(start)), auth:)
  string.contains(render(playing), "New game") |> should.be_false
  string.contains(render(playing), "href=\"/games\"") |> should.be_true
  game.valid_room("ABCD2345") |> should.be_true
  game.valid_room("") |> should.be_false
  game.valid_room("ABC/2345") |> should.be_false
  let closed = send(invited, game.Status("closed"))
  string.contains(render(closed), "Sign in") |> should.be_false
}

pub fn signed_in_players_use_their_own_actions_test() {
  let assert Ok(auth) =
    json.parse(
      "{\"subject\":\"player\",\"expiresAt\":1900000000,\"permissions\":[\"hnefatafl.live\"]}",
      session.session_decoder(),
    )
  let opening = game.init("ABCD2345", None) |> send(snapshot(start))
  let assert Some(room) = opening.room
  let read_only = game.Model(..opening, auth:)
  game.can_open(read_only) |> should.be_true
  game.can_play(read_only, room) |> should.be_false
  string.contains(
    render_room(read_only),
    "Select a piece to see its legal moves.",
  )
  |> should.be_false
  string.contains(
    render_room(opening),
    "Select a piece to see its legal moves.",
  )
  |> should.be_true
  string.contains(
    render_room(game.Model(..opening, online: False)),
    "Select a piece to see its legal moves.",
  )
  |> should.be_false
  let selected = send(opening, game.Square("E3"))
  string.contains(render_room(selected), "Choose a highlighted destination.")
  |> should.be_true
  game.allowed(read_only, "join") |> should.be_false
  game.allowed(read_only, "create") |> should.be_false
  game.allowed(read_only, "rematch") |> should.be_false
  let watch = game.init("ABCD2345", Some("watch=token"))
  game.can_open(game.Model(..watch, auth:)) |> should.be_false
  game.can_open(watch) |> should.be_true
}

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
  live.motion |> should.equal(game.Forward("opening"))
  let confirmed = send(live, one_move)
  confirmed.motion |> should.equal(live.motion)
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

pub fn move_delivery_test() {
  let first = game.init("ABCD2345", None) |> send(snapshot(start))
  let sending = first |> send(game.Square("E3")) |> send(game.Square("D3"))
  sending.delivery |> should.equal(game.Sending(game.Move("E3", "D3")))
  sending.room |> should.equal(first.room)
  send(sending, game.Square("E3")) |> should.equal(sending)
  send(sending, game.Receipt(1, 1)) |> should.equal(sending)
  send(sending, snapshot(start)) |> should.equal(sending)
  let one_move = snapshot(start <> "," <> moved)
  let saved = send(sending, one_move)
  saved.delivery |> should.equal(game.Saved)
  saved.pending |> should.be_false
  send(saved, game.Receipt(2, 1)) |> should.equal(saved)
  send(saved, game.Receipt(1, 2)) |> should.equal(saved)
  let delivered = send(saved, game.Receipt(1, 1))
  delivered.delivery |> should.equal(game.Delivered)
  send(delivered, one_move) |> should.equal(delivered)
  send(delivered, snapshot(start <> "," <> moved <> "," <> start)).delivery
  |> should.equal(game.NoDelivery)
  send(delivered, round_snapshot(start, 2, 2, "", 0)).delivery
  |> should.equal(game.NoDelivery)
  let other_move = string.replace(moved, "D3", "F3")
  let competing = send(sending, snapshot(start <> "," <> other_move))
  competing.delivery |> should.equal(game.NoDelivery)
  let assert Some(room) = competing.room
  game.frame_at(room, 1).to |> should.equal("F3")
}

pub fn preview_and_rollback_test() {
  let cells = "......................D" <> string.repeat(".", 58)
  let first =
    game.init("ABCD2345", None)
    |> send(snapshot(string.replace(start, "opening", cells)))
  let assert Some(room) = first.room
  let original = game.frame_at(room, 0)
  let sending = first |> send(game.Square("E3")) |> send(game.Square("D3"))
  let preview = board.view(sending, original) |> element.to_string
  string.contains(preview, "E3 empty") |> should.be_true
  string.contains(preview, "D3 defender") |> should.be_true
  string.contains(preview, "hf-slide") |> should.be_true
  let rejected = send(sending, game.Status("offline"))
  rejected.delivery |> should.equal(game.NoDelivery)
  rejected.pending |> should.be_false
  rejected.room |> should.equal(first.room)
  let restored = board.view(rejected, original) |> element.to_string
  string.contains(restored, "E3 defender") |> should.be_true
  string.contains(restored, "D3 empty") |> should.be_true
  string.contains(restored, "hf-slide") |> should.be_false
  game.can_play(rejected, room) |> should.be_false
  game.can_play(send(rejected, snapshot(start)), room) |> should.be_true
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
  let room = routes.GameRoom("ABCD2345", routes.GameLog, routes.latest)
  room |> routes.to_uri |> routes.from_uri |> should.equal(room)
  routes.is_sub(routes.Games, room) |> should.be_true
  game.init("ABCD2345", Some("join=secret")).invited |> should.be_true
}

pub fn panels_are_independent_and_private_links_follow_the_room_test() {
  let assert game.Snapshot(raw) = snapshot(start)
  let host = string.replace(raw, "\"watch\":\"\"", "\"watch\":\"test-token\"")
  let room =
    game.init("ABCD2345", None)
    |> send(game.Snapshot(host))
    |> send(game.ToggleRules)
    |> send(game.ShowLinks(True))
    |> send(game.Snapshot(host))
  room.id |> should.equal("ABCD2345")
  room.rules_open |> should.be_true
  room.links_open |> should.be_true
  // Escape can be followed by focus leaving the toolbar before the next render.
  let dismissed =
    room |> send(game.ShowLinks(False)) |> send(game.ShowLinks(False))
  dismissed.links_open |> should.be_false
  let changed = send(room, snapshot(start))
  changed.rules_open |> should.be_true
  changed.links_open |> should.be_false
  send(changed, game.ToggleRules).rules_open |> should.be_false
}

pub fn replay_picker_uses_the_requested_round_before_the_socket_replies_test() {
  let current =
    game.init("ABCD2345", None) |> send(round_snapshot(start, 3, 3, "", 0))
  let assert Some(room) = current.room
  let requested = current |> send(game.ChooseRound(1)) |> send(game.ToggleRules)
  game.selected_round(requested, room) |> should.equal(1)
  requested.room |> should.equal(current.room)
  let reviewing = send(requested, round_snapshot(start, 1, 3, "", 0))
  let assert Some(replay) = reviewing.room
  game.selected_round(reviewing, replay) |> should.equal(1)
  game.selected_round(send(reviewing, game.Live), replay) |> should.equal(3)
}

pub fn changed_session_clears_the_board_before_rechecking_test() {
  let opened = game.init("ABCD2345", None) |> send(snapshot(start))
  let next =
    game.clear_session(game.Model(..opened, links_open: True, online: True))
  next.auth |> should.equal(session.Pending)
  next.id |> should.equal(opened.id)
  next.room |> should.equal(None)
  next.online |> should.be_false
  next.links_open |> should.be_false
  game.can_open(next) |> should.be_false
  game.allowed(next, "move") |> should.be_false
  let invitation = game.init("ABCD2345", Some("join=secret"))
  game.clear_session(invitation).invited |> should.be_true
}

pub fn member_form_survives_live_snapshots_and_clears_on_logout_test() {
  let auth = creator()
  let assert game.Snapshot(raw) = snapshot(start)
  let open =
    raw
    |> string.replace("\"invite\":\"\"", "\"invite\":\"player-link\"")
    |> string.replace("\"ready\":true", "\"ready\":false")
    |> game.Snapshot
  let setup = game.Model(..game.init("", None), auth:)
  let #(loading, _) = game.sync_members(setup, setup, True)
  loading.members |> should.equal(game.Loading)
  let stale = game.Members("OTHER123", "[]")
  send(loading, stale) |> should.equal(loading)
  let waiting = game.Model(..game.init("ABCD2345", None), auth:) |> send(open)
  let #(waiting, _) = game.sync_members(setup, waiting, True)
  let options = "[{\"username\":\"Ola\",\"key\":\"choice\"}]"
  let host =
    waiting
    |> send(game.Members("ABCD2345", options))
    |> send(game.ToggleRules)
    |> send(open)
    |> send(game.PickOpponent(game.InviteMember("Ola")))
  host.opponent |> should.equal(game.InviteMember("Ola"))
  send(host, game.PickOpponent(game.Computer)) |> should.equal(host)
  send(host, game.PickOpponent(game.Challenge)) |> should.equal(host)
  string.contains(render_room(host), "Play against computer") |> should.be_false
  string.contains(render_room(host), "value=\"computer\"") |> should.be_false
  host.members |> should.equal(game.Available([game.Member("Ola", "choice")]))
  let #(same, _) = game.sync_members(host, host, True)
  same |> should.equal(host)
  send(host, game.Members("ABCD2345", options)) |> should.equal(host)
  let private = send(host, game.Members("ABCD2345", "[]"))
  private.opponent |> should.equal(game.PlayerLink)
  private.members |> should.equal(game.Available([]))
  send(private, game.Invite).inviting |> should.be_false
  let renamed = string.replace(options, "choice", "new-key")
  send(host, game.Members("ABCD2345", renamed)).opponent
  |> should.equal(game.PlayerLink)
  let #(left, _) = game.sync_members(host, host, False)
  left.members |> should.equal(game.Unloaded)
  left.opponent |> should.equal(game.PlayerLink)
  let pending = send(host, game.Invite)
  pending.inviting |> should.be_true
  send(pending, game.Invite) |> should.equal(pending)
  send(pending, game.InvitationResult("Try again")).opponent
  |> should.equal(game.InviteMember("Ola"))
  send(pending, game.InvitationResult("")).opponent
  |> should.equal(game.PlayerLink)
  let invalid = send(pending, game.InvitationResult("invalid invitation"))
  invalid.members |> should.equal(game.Unloaded)
  invalid.opponent |> should.equal(game.PlayerLink)
  invalid.inviting |> should.be_false
  let reset = game.clear_session(pending)
  reset.members |> should.equal(game.Unloaded)
  send(reset, game.Members("ABCD2345", options)) |> should.equal(reset)
  reset.opponent |> should.equal(game.PlayerLink)
  reset.inviting |> should.be_false
  game.can_invite(reset) |> should.be_false
  game.can_invite(game.init("", None)) |> should.be_false
}

pub fn closed_game_clears_the_board_and_host_links_test() {
  let opened = game.init("ABCD2345", None) |> send(snapshot(start))
  let closed = send(opened, game.Status("closed"))
  closed.room |> should.equal(None)
  closed.online |> should.be_false
  closed.notice |> should.equal("This game has been closed.")
}

pub fn game_tabs_preserve_the_replay_test() {
  let board =
    game.init_at("ABCD2345", None, routes.Replay(Some(1), None))
    |> send(round_snapshot(start <> "," <> moved, 1, 2, "", 0))
  let prior = send(board, game.Seek(0))
  let view = render_room(prior)
  list.each(["rules", "chat"], fn(tab) {
    string.contains(
      view,
      "href=\"/games/hnefatafl/ABCD2345?tab="
        <> tab
        <> "&amp;round=1&amp;move=0\"",
    )
    |> should.be_true
  })
}

fn restore(model: game.Model, replay: routes.Replay) -> game.Model {
  game.restore(model, replay).0
}

fn bookmark(model: game.Model) -> String {
  routes.GameRoom(model.id, routes.GameLog, model.replay) |> routes.to_string
}

fn open_bookmark(path: String) -> game.Model {
  let assert Ok(url) = uri.parse(path)
  let assert routes.GameRoom(id, _, replay) = routes.from_uri(url)
  game.init_at(id, url.fragment, replay)
}

fn displayed(model: game.Model) -> #(Int, Int) {
  let assert Some(room) = model.room
  #(room.round, game.position(model, room))
}

pub fn replay_with_each_combination_of_linked_or_omitted_coordinates_test() {
  let path = "/games/hnefatafl/ABCD2345"
  let history = start <> "," <> moved <> "," <> start
  let live = round_snapshot(history, 3, 3, "", 0)
  let archive = round_snapshot(history, 1, 3, "", 0)
  let opened = game.init("ABCD2345", None) |> send(live)
  let examples = [
    #("", live, #(3, 2)),
    #("?move=0", live, #(3, 0)),
    #("?move=1", live, #(3, 1)),
    #("?round=1", archive, #(1, 2)),
    #("?round=1&move=0", archive, #(1, 0)),
    #("?round=1&move=1", archive, #(1, 1)),
    #("?round=3", live, #(3, 2)),
    #("?round=3&move=1", live, #(3, 1)),
  ]
  list.each(examples, fn(example) {
    let #(query, snapshot, expected) = example
    let link = open_bookmark(path <> query)
    let cold = link |> send(snapshot)
    let warm = opened |> restore(link.replay) |> send(snapshot)
    list.each([cold, warm], fn(board) {
      displayed(board) |> should.equal(expected)
      bookmark(board) |> should.equal(path <> query)
      restore(board, board.replay) |> should.equal(board)
      let reset = game.clear_session(board)
      reset.room |> should.equal(None)
      reset.replay |> should.equal(link.replay)
      reset |> send(snapshot) |> displayed |> should.equal(expected)
    })
  })
}

pub fn local_controls_produce_refreshable_positions_and_can_return_to_latest_test() {
  let path = "/games/hnefatafl/ABCD2345"
  let history = start <> "," <> moved <> "," <> start
  let live = round_snapshot(history, 3, 3, "", 0)
  let old = round_snapshot(history, 1, 3, "", 0)
  let current = game.init("ABCD2345", None) |> send(live)
  let paused = current |> send(game.Seek(0))
  bookmark(paused) |> should.equal(path <> "?round=3&move=0")
  paused.socket_round |> should.equal(None)
  paused |> send(game.Seek(2)) |> bookmark |> should.equal(path)
  let requested = paused |> send(game.ChooseRound(1))
  bookmark(requested) |> should.equal(path <> "?round=1")
  displayed(requested) |> should.equal(displayed(paused))
  let archive = send(requested, old)
  displayed(archive) |> should.equal(#(1, 2))
  let position = archive |> send(game.Seek(1))
  bookmark(position) |> should.equal(path <> "?round=1&move=1")
  bookmark(position)
  |> open_bookmark
  |> send(old)
  |> displayed
  |> should.equal(displayed(position))
  position
  |> send(game.Seek(2))
  |> bookmark
  |> should.equal(path <> "?round=1")
  let returned = position |> send(game.Live) |> send(live)
  bookmark(returned) |> should.equal(path)
  displayed(returned) |> should.equal(#(3, 2))
  position
  |> send(game.ChooseRound(3))
  |> send(live)
  |> should.equal(returned)
}

pub fn pending_move_waits_for_the_matching_round_and_ignores_stale_replies_test() {
  let live = round_snapshot(start, 3, 3, "", 0)
  let first = round_snapshot(start <> "," <> moved, 1, 3, "", 0)
  let second =
    round_snapshot(start <> "," <> moved <> "," <> start, 2, 3, "", 0)
  let loading =
    game.init("ABCD2345", None)
    |> send(live)
    |> send(game.ChooseRound(1))
    |> restore(routes.Replay(Some(2), Some(2)))
    |> restore(routes.Replay(Some(2), Some(1)))
  loading.socket_round |> should.equal(Some(2))
  displayed(loading) |> should.equal(#(3, 0))
  loading
  |> send(first)
  |> send(live)
  |> send(game.Seek(0))
  |> should.equal(loading)
  let loaded = loading |> send(second)
  displayed(loaded) |> should.equal(#(2, 1))
  loaded |> send(first) |> should.equal(loaded)
  loaded |> send(round_snapshot(start, 2, 3, "", 0)) |> should.equal(loaded)
  let back = loaded |> restore(routes.Replay(None, Some(0)))
  back |> send(second) |> should.equal(back)
  back |> send(live) |> displayed |> should.equal(#(3, 0))
}

pub fn move_controls_follow_the_displayed_round_while_the_picker_stays_available_test() {
  let history = start <> "," <> moved <> "," <> start
  let live = round_snapshot(history, 3, 3, "", 0)
  let current = game.init("ABCD2345", None) |> send(live) |> send(game.Seek(1))
  let requested = current |> send(game.ChooseRound(1))
  let switched = requested |> send(game.ChooseRound(2))
  let late = switched |> send(round_snapshot(history, 1, 3, "", 0))
  let loaded = late |> send(round_snapshot(history, 2, 3, "", 0))
  let returning = loaded |> send(game.Live)
  list.each([requested, switched, late, returning], fn(model) {
    let assert Some(room) = model.room
    game.replay_ready(model, room) |> should.be_false
    let view = render_room(model)
    let assert Ok(#(before, controls)) = string.split_once(view, "<fieldset")
    let assert Ok(#(attrs, _)) = string.split_once(controls, ">")
    string.contains(attrs, "disabled") |> should.be_true
    string.contains(
      before,
      "Loading game " <> int.to_string(game.selected_round(model, room)),
    )
    |> should.be_true
    let assert Ok(#(_, picker)) = string.split_once(before, "<select")
    let assert Ok(#(picker, _)) = string.split_once(picker, ">")
    string.contains(picker, "disabled") |> should.be_false
    send(model, game.Seek(0)) |> should.equal(model)
  })
  list.each([current, loaded, send(returning, live)], fn(model) {
    let assert Some(room) = model.room
    game.replay_ready(model, room) |> should.be_true
    let assert Ok(#(_, controls)) =
      string.split_once(render_room(model), "<fieldset")
    let assert Ok(#(attrs, _)) = string.split_once(controls, ">")
    string.contains(attrs, "disabled") |> should.be_false
    send(model, game.Seek(0)).cursor |> should.equal(Some(0))
  })
}

pub fn choosing_the_last_numbered_move_follows_new_moves_test() {
  let live =
    game.init("ABCD2345", None)
    |> send(snapshot(start <> "," <> moved))
    |> send(game.Seek(0))
    |> send(game.Seek(1))
  live.replay |> should.equal(routes.latest)
  live
  |> send(snapshot(start <> "," <> moved <> "," <> start))
  |> displayed
  |> should.equal(#(1, 2))
}

pub fn explicit_last_move_stays_pinned_through_live_play_and_rematch_test() {
  let path = "/games/hnefatafl/ABCD2345"
  let initial = snapshot(start <> "," <> moved)
  let played = snapshot(start <> "," <> moved <> "," <> start)
  let next = round_snapshot(start, 2, 2, "", 0)
  let paused = open_bookmark(path <> "?move=1") |> send(initial)
  paused.cursor |> should.equal(Some(1))
  let later = paused |> send(game.Status("offline")) |> send(played)
  displayed(later) |> should.equal(#(1, 1))
  let pinned = later |> send(next)
  displayed(pinned) |> should.equal(#(1, 1))
  bookmark(pinned) |> should.equal(path <> "?round=1&move=1")
  let live = paused |> send(game.Live) |> send(played)
  displayed(live) |> should.equal(#(1, 2))
  live |> send(initial) |> should.equal(live)
  live |> send(next) |> displayed |> should.equal(#(2, 0))
  let fixed = open_bookmark(path <> "?round=1") |> send(initial) |> send(played)
  displayed(fixed) |> should.equal(#(1, 2))
  let rematch =
    round_snapshot(start <> "," <> moved <> "," <> start, 1, 2, "", 0)
  fixed |> send(rematch) |> displayed |> should.equal(#(1, 2))
}

pub fn returning_to_latest_from_a_linked_current_round_is_immediate_test() {
  let path = "/games/hnefatafl/ABCD2345"
  let loaded =
    open_bookmark(path <> "?round=1&move=0")
    |> send(snapshot(start <> "," <> moved))
  let live = send(loaded, game.Live)
  // Inspect the model before a fresh live subscription has sent anything.
  bookmark(live) |> should.equal(path)
  live.socket_round |> should.equal(None)
  displayed(live) |> should.equal(#(1, 1))
  restore(loaded, routes.latest) |> should.equal(live)
  send(loaded, game.Seek(1)) |> should.equal(live)
  live
  |> send(round_snapshot(start, 2, 2, "", 0))
  |> displayed
  |> should.equal(#(2, 0))
}

pub fn invalid_replay_targets_recover_without_bypassing_private_games_test() {
  let path = "/games/hnefatafl/ABCD2345"
  let old = round_snapshot(start <> "," <> moved, 1, 2, "", 0)
  let short = open_bookmark(path <> "?round=1&move=99") |> send(old)
  displayed(short) |> should.equal(#(1, 1))
  bookmark(short) |> should.equal(path <> "?round=1")
  let unknown = open_bookmark(path <> "?round=99&move=1")
  let fallback = send(unknown, game.Status("invalid round"))
  fallback.socket_round |> should.equal(None)
  bookmark(fallback) |> should.equal(path)
  let private = send(unknown, game.Status("private"))
  private.room |> should.equal(None)
  private.replay |> should.equal(unknown.replay)
  string.contains(private.notice, "private") |> should.be_true
}

fn render_room(model: game.Model) -> String {
  room_view.view(
    model,
    routes.GameLog,
    fn(msg) { msg },
    Some(element.text("Chat")),
    0,
  )
  |> element.to_string
}

pub fn computer_choice_is_independent_of_live_members_test() {
  let setup = game.Model(..game.init("", None), auth: creator())
  let #(loading, _) = game.sync_members(setup, setup, True)
  let chosen = send(loading, game.PickOpponent(game.Computer))
  chosen
  |> send(game.PickSide("attackers"))
  |> game.create_body
  |> json.to_string
  |> should.equal("{\"side\":\"attackers\",\"computer\":true}")
  let empty = send(chosen, game.Members("", "[]"))
  let unavailable = send(empty, game.Members("", ""))
  let retry = send(unavailable, game.RetryMembers)
  let #(retrying, _) = game.sync_members(retry, retry, True)
  let available =
    send(
      retrying,
      game.Members("", "[{\"username\":\"Computer\",\"key\":\"choice\"}]"),
    )
  list.each([chosen, empty, unavailable, retrying, available], fn(model) {
    model.opponent |> should.equal(game.Computer)
    let html = render_room(model)
    string.contains(html, "Play against computer") |> should.be_true
    string.contains(html, "value=\"computer\" selected") |> should.be_true
    let assert Ok(#(_, field)) = string.split_once(html, "id=\"game-member\"")
    let assert Ok(#(field, _)) = string.split_once(field, "</select>")
    string.contains(field, "disabled") |> should.be_false
    send(model, game.Create).pending |> should.be_true
  })
  let human = send(available, game.PickOpponent(game.InviteMember("Computer")))
  string.contains(render_room(human), "Computer (member)") |> should.be_true
  string.contains(render_room(human), "Create and invite") |> should.be_true
  game.create_body(human)
  |> json.to_string
  |> should.equal(
    "{\"side\":\"defenders\",\"username\":\"Computer\",\"member_key\":\"choice\"}",
  )
  let issuing = send(human, game.PickOpponent(game.Challenge))
  send(issuing, game.Members("", "[]")).opponent |> should.equal(game.Challenge)
  string.contains(render_room(issuing), "value=\"@jst\" selected")
  |> should.be_true
  game.clear_session(available).opponent |> should.equal(game.PlayerLink)
}

fn against_computer(msg: game.Msg) -> game.Msg {
  let assert game.Snapshot(raw) = msg
  string.replace(
    raw,
    "\"ready\":true",
    "\"ready\":true,\"computer\":true,\"opponent\":\"Computer\"",
  )
  |> game.Snapshot
}

pub fn computer_turn_keeps_warnings_without_browser_receipts_test() {
  let opening =
    game.init("ABCD2345", None) |> send(against_computer(snapshot(start)))
  let sending = opening |> send(game.Square("E3")) |> send(game.Square("D3"))
  sending.delivery |> should.equal(game.Sending(game.Move("E3", "D3")))
  let warning =
    moved
    |> string.replace("\"targets\":[]", "\"targets\":[\"C1\"]")
    |> string.replace("\"warning\":\"\"", "\"warning\":\"Raichi\"")
  let history = start <> "," <> warning
  let assert game.Snapshot(raw) = against_computer(snapshot(history))
  let waiting =
    send(
      sending,
      game.Snapshot(string.replace(
        raw,
        "[{\"from\":\"E3\",\"to\":\"D3\"}]",
        "[]",
      )),
    )
  let assert Some(room) = waiting.room
  room.computer |> should.be_true
  game.can_play(waiting, room) |> should.be_false
  waiting.delivery |> should.equal(game.NoDelivery)
  send(waiting, game.Receipt(1, 1)) |> should.equal(waiting)
  let html = render_room(waiting)
  string.contains(html, "Raichi · C1 · Computer is thinking…") |> should.be_true
  string.contains(html, "Waiting for delivery") |> should.be_false
  string.contains(html, "Delivered to opponent") |> should.be_false
  let replay =
    waiting
    |> send(against_computer(round_snapshot(start, 2, 2, "", 0)))
    |> send(game.ChooseRound(1))
    |> send(against_computer(round_snapshot(history, 1, 2, "", 0)))
  let assert Some(archived) = replay.room
  archived.computer |> should.be_true
  string.contains(render_room(replay), "Computer is thinking…")
  |> should.be_false

  // The socket may deliver the human move and the computer reply together.
  let next = against_computer(snapshot(history <> "," <> start))
  let replied = send(sending, next)
  let assert Some(latest) = replied.room
  game.latest(latest) |> should.equal(2)
  game.can_play(replied, latest) |> should.be_true
  replied.delivery |> should.equal(game.NoDelivery)
  string.contains(render_room(replied), "Computer is thinking…")
  |> should.be_false
}

pub fn turn_and_receipt_updates_keep_the_same_player_slots_test() {
  let opening = game.init("ABCD2345", None) |> send(snapshot(start))
  let next = send(opening, snapshot(start <> "," <> moved))
  let before = render_room(opening)
  let after = render_room(game.Model(..next, delivery: game.Delivered))
  let assert Ok(#(toolbar, _)) = string.split_once(after, "role=\"tablist\"")
  string.contains(before, "You · Defenders to move") |> should.be_true
  string.contains(after, "Guest · Attackers to move") |> should.be_true
  string.contains(before, "Review move") |> should.be_false
  string.contains(after, "Review move") |> should.be_true
  string.contains(toolbar, "Delivered to opponent") |> should.be_false
  string.contains(after, "Delivered to opponent") |> should.be_true
  string.split(before, "data-ui=\"participant\"")
  |> list.length
  |> should.equal(3)
  string.split(after, "data-ui=\"participant\"")
  |> list.length
  |> should.equal(3)
}

pub fn waiting_seats_distinguish_reservations_from_revocation_test() {
  let model = game.init("ABCD2345", None) |> send(snapshot(start))
  let assert Some(room) = model.room
  let seat = fn(version, member) {
    render_room(
      game.Model(
        ..model,
        room: Some(
          game.Room(
            ..room,
            ready: False,
            legal: [],
            invite_version: version,
            invited_member: member,
          ),
        ),
      ),
    )
  }
  let revoked = seat(0, "")
  string.contains(revoked, "Closed · Attackers") |> should.be_true
  string.contains(revoked, "Open seat") |> should.be_false
  let reserved = seat(1, "")
  string.contains(reserved, "Reserved · Attackers") |> should.be_true
  string.contains(reserved, "Open seat") |> should.be_false
  let named = seat(1, "Alice")
  string.contains(named, "Seat reserved for Alice") |> should.be_true
  string.contains(named, "Withdraw invitation") |> should.be_false
}

pub fn replay_points_to_the_current_game_even_when_finished_test() {
  let history =
    start <> "," <> string.replace(moved, "\"end\":\"\"", "\"end\":\"escape\"")
  let model = game.init("ABCD2345", None)
  let ended = send(model, round_snapshot(history, 2, 2, "", 0))
  string.contains(render_room(ended), "Current · 2") |> should.be_true
  string.contains(render_room(ended), " · Live") |> should.be_false
  let replay =
    ended
    |> send(game.ChooseRound(1))
    |> send(round_snapshot(history, 1, 2, "", 0))
  string.contains(render_room(replay), "Back to current game") |> should.be_true
  string.contains(render_room(replay), "Offer rematch") |> should.be_false
}

fn computer_player() -> game.Model {
  let assert Ok(auth) =
    json.parse(
      "{\"subject\":\"player\",\"expiresAt\":1900000000,\"permissions\":[\"hnefatafl.live\",\"hnefatafl.move\",\"hnefatafl.create\"]}",
      session.session_decoder(),
    )
  game.Model(..game.init("ABCD2345", None), auth:)
  |> send(against_computer(snapshot(start)))
}

pub fn computer_settings_scope_test() {
  let player = computer_player()
  let assert Some(room) = player.room
  let spectator =
    game.Model(..player, room: Some(game.Room(..room, role: "spectator")))
  let human = send(player, snapshot(start))
  let readonly = game.Model(..player, auth: creator())
  list.each([spectator, human, readonly], fn(model) {
    string.contains(render_room(model), "?tab=computer") |> should.be_false
    string.contains(render_room(model), "Branch from here") |> should.be_false
    send(model, game.Edit(bot.Time, "900")) |> should.equal(model)
    send(model, game.SubmitComputer(game.Fork)) |> should.equal(model)
  })
  string.contains(render_room(player), "?tab=computer") |> should.be_true
  let pending = send(player, game.SubmitComputer(game.Fork))
  pending.changing |> should.equal(Some(game.Fork))
  send(pending, game.SubmitComputer(game.Fork)) |> should.equal(pending)
  let branch = send(pending, game.ComputerResult(game.Fork, ""))
  branch.replay |> should.equal(routes.latest)
  branch.cursor |> should.equal(None)
}

pub fn computer_draft_and_budget_test() {
  let player = computer_player()
  let setup = game.Model(..player, id: "", room: None, opponent: game.Computer)
  let invalid =
    setup |> send(game.Edit(bot.Time, "0")) |> send(game.Edit(bot.Steps, ""))
  send(invalid, game.Create).pending |> should.be_false
  let changed =
    invalid
    |> send(game.Edit(bot.Steps, "300"))
    |> send(game.Edit(bot.Seed, "91"))
  send(changed, game.Create).pending |> should.be_true
  let body = game.create_body(changed) |> json.to_string
  string.contains(body, "\"seed\":91") |> should.be_true
  string.contains(body, "\"steps\":300") |> should.be_true
  let draft =
    player
    |> send(game.Edit(bot.Difficulty, "Easy"))
    |> send(game.Edit(bot.Seed, "42"))
  let live =
    draft
    |> send(against_computer(snapshot(start <> "," <> moved)))
    |> send(game.ToggleSound)
  live.draft |> should.equal(draft.draft)
  send(live, game.SubmitComputer(game.Fork)).changing |> should.equal(None)
  send(live, game.Edit(bot.Time, "5001"))
  |> send(game.SubmitComputer(game.Save))
  |> fn(m) { m.changing }
  |> should.equal(None)
  send(live, game.SubmitComputer(game.Save)).changing
  |> should.equal(Some(game.Save))
  send(live, game.ResetDraft).draft |> should.equal(bot.normal)
  game.clear_session(live).draft |> should.equal(bot.normal)
  send(draft, game.Edit(bot.Difficulty, "Hard")).draft.seed
  |> should.equal("42")
}

pub fn computer_report_replay_test() {
  let player = computer_player()
  let assert game.Snapshot(raw) =
    against_computer(round_snapshot(start <> "," <> moved, 2, 2, "", 0))
  let report =
    "{\"ply\":1,\"elapsed_us\":5000123,\"steps\":1265000,\"depth\":4,\"rank\":2,\"candidates\":4,\"stop\":\"cap\",\"settings\":{\"time_ms\":5000,\"steps\":0,\"depth\":12,\"top\":4,\"odds\":\"log\",\"coefficient\":2.5,\"seed\":7}}"
  let lines =
    "[{\"number\":16,\"branch\":0,\"parent\":0,\"ply\":0},{\"number\":16,\"branch\":1,\"parent\":1,\"ply\":0}]"
  let data =
    string.replace(
      raw,
      "\"computer\":true",
      "\"computer\":true,\"reports\":[" <> report <> "],\"lines\":" <> lines,
    )
  let model = send(player, game.Snapshot(data))
  let html = render_room(model)
  list.each(
    [
      "↳ Round 16.1", "From Round 16 · Move 0",
      "5 s limit reached. Used depth 4.", "1,265,000 steps", "Pick 2 of 4",
      "Seed 7",
    ],
    fn(part) { string.contains(html, part) |> should.be_true },
  )
  let draft = model |> send(game.Seek(0)) |> send(game.LoadSearch)
  draft.draft
  |> should.equal(bot.Settings("0", "1265000", "12", "4", "log", "2.5", "7"))
  bot.changed(bot.Settings(..draft.draft, coefficient: "2.50"), draft.draft)
  |> should.be_false
  bot.label(16, 10) |> should.equal("↳ Round 16.10")
}

pub fn fork_returns_to_live_for_either_confirmation_order_test() {
  let reviewing =
    computer_player()
    |> send(against_computer(snapshot(start <> "," <> moved)))
    |> send(game.Seek(0))
  let pending = send(reviewing, game.SubmitComputer(game.Fork))
  let new_board = against_computer(round_snapshot(start, 2, 2, "", 0))
  let confirmed = game.ComputerResult(game.Fork, "")
  list.each(
    [
      pending |> send(new_board) |> send(confirmed),
      pending |> send(confirmed) |> send(new_board),
    ],
    fn(model) {
      displayed(model) |> should.equal(#(2, 0))
      model.replay |> should.equal(routes.latest)
      model.changing |> should.equal(None)
    },
  )
  // Another tab's fork leaves the reviewer's position intact.
  let pinned = send(reviewing, new_board)
  displayed(pinned) |> should.equal(#(1, 0))
  pinned.replay |> should.equal(routes.Replay(Some(1), Some(0)))
  pinned.socket_round |> should.equal(Some(1))
}

pub fn changing_top_count_keeps_hidden_odds_test() {
  let original =
    bot.normal
    |> bot.edit(bot.Difficulty, "Easy")
    |> bot.edit(bot.Odds, "log")
    |> bot.edit(bot.Coefficient, "2.5")
  let one = bot.edit(original, bot.Top, "1")
  let twelve = bot.edit(one, bot.Top, "12")
  twelve.odds |> should.equal("log")
  twelve.coefficient |> should.equal("2.5")
  let unfinished = bot.edit(one, bot.Coefficient, "")
  let assert Ok(_) = bot.encode(unfinished)
  let assert Error(_) = bot.encode(bot.edit(unfinished, bot.Top, "12"))
  let assert Ok(_) = bot.encode(bot.edit(unfinished, bot.Odds, "equal"))
}

pub fn settings_conflicts_require_a_choice_test() {
  let player = computer_player()
  let draft = send(player, game.Edit(bot.Steps, "4321"))
  let assert game.Snapshot(raw) = against_computer(snapshot(start))
  let settings = bot.Settings(..bot.normal, seed: "997")
  let assert Ok(encoded) = bot.encode(settings)
  let remote =
    game.Snapshot(string.replace(
      raw,
      "\"computer\":true",
      "\"computer\":true,\"settings_version\":1,\"settings\":"
        <> json.to_string(encoded),
    ))
  let conflict = send(draft, remote) |> send(remote)
  conflict.settings_conflict |> should.be_true
  conflict.draft |> should.equal(draft.draft)
  send(conflict, game.SubmitComputer(game.Save)).changing |> should.equal(None)
  send(conflict, game.SubmitComputer(game.Fork)).changing |> should.equal(None)
  let kept = send(conflict, game.KeepDraft)
  kept.draft |> should.equal(draft.draft)
  kept.settings_conflict |> should.be_false
  send(kept, game.SubmitComputer(game.Save)).changing
  |> should.equal(Some(game.Save))
  let reset = send(conflict, game.ResetDraft)
  reset.draft |> should.equal(settings)
  reset.settings_conflict |> should.be_false
  send(player, remote).draft |> should.equal(settings)
  let own =
    player
    |> send(game.Edit(bot.Seed, "997"))
    |> send(game.SubmitComputer(game.Save))
  send(own, remote).settings_conflict |> should.be_false
  game.clear_session(conflict).settings_conflict |> should.be_false
}
