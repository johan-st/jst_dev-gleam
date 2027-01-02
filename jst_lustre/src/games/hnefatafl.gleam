//// Hnefatafl room model. Only server snapshots advance the game.

import games/computer as bot
import gleam/dict.{type Dict}
import gleam/dynamic/decode
import gleam/int
import gleam/json
import gleam/list
import gleam/option.{type Option, None, Some}
import gleam/result
import gleam/string
import lustre/effect.{type Effect}
import routes.{type Replay, Replay}
import session

pub type Move {
  Move(from: String, to: String)
}

pub type Frame {
  Frame(
    board: String,
    turn: String,
    from: String,
    to: String,
    captures: List(String),
    targets: List(String),
    warning: String,
    winner: String,
    end: String,
  )
}

pub type Room {
  Room(
    role: String,
    ready: Bool,
    history: List(Frame),
    legal: List(Move),
    invite: String,
    invited_member: String,
    invite_version: Int,
    challenge: Bool,
    opponent: String,
    computer: Bool,
    settings: bot.Settings,
    settings_version: Int,
    reports: Dict(Int, bot.Report),
    lines: List(bot.Line),
    watch: String,
    round: Int,
    current_round: Int,
    rematch: String,
    rematch_version: Int,
  )
}

/// A single step between displayed positions. Jumps have no invented path.
pub type Motion {
  Still
  Forward(previous_board: String)
  Backward(undone: Frame)
}

/// Sending is a visual preview only. Saved requires the authoritative frame,
/// and Delivered also requires a receipt from the other seat's browser.
pub type Delivery {
  NoDelivery
  Sending(Move)
  Saved
  Delivered
}

pub type Member {
  Member(username: String, key: String)
}

/// Only a member invitation depends on the live member directory.
pub type Opponent {
  PlayerLink
  Computer
  Challenge
  InviteMember(String)
}

pub type Picker {
  Unloaded
  Loading
  Unavailable
  Available(List(Member))
}

pub type Change {
  Save
  Fork
}

pub type Model {
  Model(
    auth: session.Session,
    watch_link: Bool,
    id: String,
    side: String,
    room: Option(Room),
    // A live subscription can also serve a pinned move in the current round.
    socket_round: Option(Int),
    replay: Replay,
    selected: String,
    // The displayed cursor stays on the old board until the requested one arrives.
    cursor: Option(Int),
    online: Bool,
    pending: Bool,
    delivery: Delivery,
    invited: Bool,
    challenge_link: Bool,
    unconfirmed: Bool,
    notice: String,
    copied: String,
    motion: Motion,
    sound: Bool,
    opponent: Opponent,
    members: Picker,
    inviting: Bool,
    rules_open: Bool,
    links_open: Bool,
    draft: bot.Settings,
    settings_conflict: Bool,
    changing: Option(Change),
    tuning_open: Bool,
  )
}

pub type Msg {
  SignIn
  PickSide(String)
  PickOpponent(Opponent)
  Members(String, String)
  RetryMembers
  Invite
  Withdraw
  InvitationResult(String)
  Create
  Created(String, Bool)
  Join
  RetryConnection
  Snapshot(String)
  Receipt(round: Int, ply: Int)
  Status(String)
  Square(String)
  Seek(Int)
  Live
  Copy(String, String)
  Copied(String)
  ToggleSound
  ToggleRules
  ShowLinks(Bool)
  Rematch(String)
  ChooseRound(Int)
  Edit(bot.Field, String)
  ResetDraft
  KeepDraft
  LoadSearch
  ToggleTuning
  SubmitComputer(Change)
  ComputerResult(Change, String)
}

@external(javascript, "./sound.ffi.mjs", "sound_enabled")
fn sound_enabled() -> Bool

@external(javascript, "./sound.ffi.mjs", "set_sound")
fn set_sound(enabled: Bool) -> Nil

@external(javascript, "./sound.ffi.mjs", "play")
fn play(cue: String) -> Nil

fn sound(model: Model, cue: String) -> Effect(Msg) {
  case model.sound {
    True -> effect.from(fn(_) { play(cue) })
    False -> effect.none()
  }
}

@external(javascript, "./hnefatafl.ffi.mjs", "connect")
fn connect(
  id: String,
  round: Int,
  accepted_attempt: String,
  receive: fn(String) -> Nil,
  delivered: fn(Int, Int) -> Nil,
  status: fn(String) -> Nil,
) -> Nil

@external(javascript, "./hnefatafl.ffi.mjs", "boardDecoded")
fn board_decoded(id: String, ok: Bool) -> Nil

@external(javascript, "./hnefatafl.ffi.mjs", "acknowledge")
fn acknowledge(id: String, round: Int, ply: Int) -> Nil

@external(javascript, "./hnefatafl.ffi.mjs", "leave")
fn leave() -> Nil

@external(javascript, "./hnefatafl.ffi.mjs", "create")
fn create(
  body: json.Json,
  created: fn(String, Bool) -> Nil,
  failed: fn(String) -> Nil,
) -> Nil

@external(javascript, "./hnefatafl.ffi.mjs", "move")
fn move(
  id: String,
  round: Int,
  from: String,
  to: String,
  ply: Int,
  failed: fn(String) -> Nil,
) -> Nil

@external(javascript, "./hnefatafl.ffi.mjs", "rematch")
fn rematch(
  id: String,
  round: Int,
  version: Int,
  action: String,
  failed: fn(String) -> Nil,
) -> Nil

@external(javascript, "./hnefatafl.ffi.mjs", "computer_command")
fn computer_command(
  id: String,
  kind: String,
  body: json.Json,
  done: fn(String) -> Nil,
) -> Nil

@external(javascript, "./hnefatafl.ffi.mjs", "copy_link")
fn copy_link(kind: String, token: String, copied: fn(String) -> Nil) -> Nil

/// Private URL shown only when the host expands the sharing controls.
@external(javascript, "./hnefatafl.ffi.mjs", "link")
pub fn link(kind: String, token: String) -> String

@external(javascript, "./hnefatafl.ffi.mjs", "invite")
fn invite(
  id: String,
  username: String,
  member_key: String,
  version: Int,
  done: fn(String) -> Nil,
) -> Nil

/// Match the eight-character room token used by the game service.
pub fn valid_room(id: String) -> Bool {
  string.length(id) == 8
  && list.all(string.to_graphemes(id), fn(c) {
    string.contains("ABCDEFGHIJKLMNOPQRSTUVWXYZ234567", c)
  })
}

/// Build the page model. Joining a seat requires a deliberate click.
pub fn init(id: String, fragment: Option(String)) -> Model {
  init_at(id, fragment, routes.latest)
}

/// Keep the requested position until the server supplies its board.
pub fn init_at(id: String, fragment: Option(String), replay: Replay) -> Model {
  let invited = case fragment {
    Some("join=" <> _) | Some("challenge=" <> _) -> True
    _ -> False
  }
  Model(
    auth: session.Unauthenticated,
    watch_link: case fragment {
      Some("watch=" <> _) -> True
      _ -> False
    },
    id:,
    side: "defenders",
    room: None,
    socket_round: replay.round,
    replay:,
    selected: "",
    cursor: None,
    online: False,
    pending: False,
    delivery: NoDelivery,
    invited:,
    challenge_link: case fragment {
      Some("challenge=" <> _) -> True
      _ -> False
    },
    unconfirmed: fragment == Some("unconfirmed"),
    notice: "",
    copied: "",
    motion: Still,
    sound: sound_enabled(),
    opponent: PlayerLink,
    members: Unloaded,
    inviting: False,
    rules_open: False,
    links_open: False,
    draft: bot.normal,
    settings_conflict: False,
    changing: None,
    tuning_open: False,
  )
}

/// Drop the prior seat and board while the browser checks a changed session.
/// Retain the current route so the verified session can reconnect.
pub fn clear_session(model: Model) -> Model {
  Model(
    ..init_at(model.id, None, model.replay),
    auth: session.Pending,
    invited: model.invited,
    challenge_link: model.challenge_link,
    watch_link: model.watch_link,
  )
}

/// Signed-in controls reflect the session's Scion hints. Guest sessions have a
/// separate, game-only grant. The gateway checks both on every command.
pub fn allowed(model: Model, action: String) -> Bool {
  case model.auth {
    session.Pending -> False
    session.Unauthenticated ->
      case action {
        "join" | "watch" | "live" | "move" | "rematch" -> True
        _ -> False
      }
    session.Authenticated(_) ->
      session.permission_any(model.auth, ["hnefatafl." <> action])
  }
}

/// Visitors can start a game by link or challenge with their browser seat.
pub fn can_host(model: Model) -> Bool {
  model.auth == session.Unauthenticated || can_invite(model)
}

/// Targeted invitations and the member directory require account permissions.
pub fn can_invite(model: Model) -> Bool {
  allowed(model, "create") && allowed(model, "live")
}

/// Guests can host by link or challenge. Only setup offers a computer or challenge.
pub fn can_choose(model: Model, opponent: Opponent) -> Bool {
  case opponent {
    PlayerLink -> can_host(model)
    Challenge -> model.id == "" && can_host(model)
    Computer -> model.id == "" && can_invite(model)
    InviteMember(_) -> can_invite(model)
  }
}

@external(javascript, "./hnefatafl.ffi.mjs", "members")
fn members(receive: fn(String) -> Nil) -> Nil

@external(javascript, "./hnefatafl.ffi.mjs", "stop_members")
fn stop_members() -> Nil

fn member_decoder() -> decode.Decoder(Member) {
  use username <- decode.field("username", decode.string)
  use key <- decode.field("key", decode.string)
  decode.success(Member(username, key))
}

/// Keep one filtered directory open while the player can choose an opponent.
pub fn sync_members(
  previous: Model,
  model: Model,
  active: Bool,
) -> #(Model, Effect(Msg)) {
  let choosing = case model.room {
    None -> model.id == ""
    Some(room) -> room.invite != "" && !room.ready && !room.challenge
  }
  case
    active && choosing && can_invite(model) && can_open(model),
    model.members
  {
    True, Unloaded -> #(
      Model(..model, members: Loading),
      effect.from(fn(dispatch) {
        members(fn(raw) { dispatch(Members(model.id, raw)) })
      }),
    )
    False, _ if previous.members != Unloaded -> #(
      Model(..model, members: Unloaded, opponent: PlayerLink),
      effect.from(fn(_) { stop_members() }),
    )
    _, _ -> #(model, effect.none())
  }
}

fn selected_member(model: Model) -> String {
  case model.opponent {
    InviteMember(name) -> string.trim(name)
    _ -> ""
  }
}

/// Encode only the fields belonging to the selected kind of game.
pub fn create_body(model: Model) -> json.Json {
  let fields = case model.opponent {
    PlayerLink -> [#("mode", json.string("link"))]
    Challenge -> [#("mode", json.string("challenge"))]
    Computer -> {
      let fields = [#("computer", json.bool(True))]
      case bot.encode(model.draft) {
        Ok(settings) if model.draft != bot.normal -> [
          #("settings", settings),
          ..fields
        ]
        _ -> fields
      }
    }
    InviteMember(_) -> {
      let name = selected_member(model)
      [
        #("username", json.string(name)),
        #("member_key", json.string(member_key(model, name))),
      ]
    }
  }
  json.object([#("side", json.string(model.side)), ..fields])
}

fn member_key(model: Model, name: String) -> String {
  case model.members {
    Available(options) ->
      case list.find(options, fn(m) { m.username == name }) {
        Ok(member) -> member.key
        Error(_) -> ""
      }
    _ -> ""
  }
}

/// Opening a room requires live access in addition to the invitation action.
pub fn can_open(model: Model) -> Bool {
  allowed(model, "live")
  && { !model.watch_link || model.room != None || allowed(model, "watch") }
}

/// Close the previous room and subscribe only while its page is active.
pub fn start(model: Model) -> Effect(Msg) {
  start_room(model, "")
}

/// Reuse the attempt only when navigating directly from a confirmed member seat.
pub fn start_room(model: Model, accepted_attempt: String) -> Effect(Msg) {
  use dispatch <- effect.from
  leave()
  case model.id, model.invited, can_open(model) {
    "", _, _ | _, True, _ | _, _, False -> Nil
    _, False, True ->
      connect(
        model.id,
        option.unwrap(model.socket_round, 0),
        accepted_attempt,
        fn(raw) { dispatch(Snapshot(raw)) },
        fn(round, ply) { dispatch(Receipt(round, ply)) },
        fn(text) { dispatch(Status(text)) },
      )
  }
}

fn frame_decoder() -> decode.Decoder(Frame) {
  use board <- decode.field("board", decode.string)
  use turn <- decode.field("turn", decode.string)
  use from <- decode.field("from", decode.string)
  use to <- decode.field("to", decode.string)
  use captures <- decode.field("captures", decode.list(decode.string))
  use targets <- decode.field("targets", decode.list(decode.string))
  use warning <- decode.field("warning", decode.string)
  use winner <- decode.field("winner", decode.string)
  use end <- decode.field("end", decode.string)
  decode.success(Frame(
    board,
    turn,
    from,
    to,
    captures,
    targets,
    warning,
    winner,
    end,
  ))
}

fn room_decoder() -> decode.Decoder(Room) {
  let move_decoder = {
    use from <- decode.field("from", decode.string)
    use to <- decode.field("to", decode.string)
    decode.success(Move(from, to))
  }
  use role <- decode.field("role", decode.string)
  use ready <- decode.field("ready", decode.bool)
  use history <- decode.field("history", decode.list(frame_decoder()))
  use legal <- decode.field("legal", decode.list(move_decoder))
  use invite <- decode.field("invite", decode.string)
  use invited_member <- decode.optional_field("invited", "", decode.string)
  use invite_version <- decode.optional_field("invite_version", 0, decode.int)
  use challenge <- decode.optional_field("challenge", False, decode.bool)
  use opponent <- decode.optional_field("opponent", "", decode.string)
  use computer <- decode.optional_field("computer", False, decode.bool)
  use settings <- decode.optional_field(
    "settings",
    bot.normal,
    bot.settings_decoder(),
  )
  use settings_version <- decode.optional_field(
    "settings_version",
    0,
    decode.int,
  )
  use reports <- decode.optional_field(
    "reports",
    [],
    decode.list(bot.report_decoder()),
  )
  use lines <- decode.optional_field(
    "lines",
    [],
    decode.list(bot.line_decoder()),
  )
  use watch <- decode.field("watch", decode.string)
  use round <- decode.field("round", decode.int)
  use current_round <- decode.field("current_round", decode.int)
  use rematch <- decode.field("rematch", decode.string)
  use version <- decode.field("rematch_version", decode.int)
  decode.success(Room(
    role,
    ready,
    history,
    legal,
    invite,
    invited_member,
    invite_version,
    challenge,
    opponent,
    computer,
    settings,
    settings_version,
    dict.from_list(reports),
    lines,
    watch,
    round,
    current_round,
    rematch,
    version,
  ))
}

/// The displayed round and branch are separate from the server's command ID.
pub fn line(room: Room, round: Int) -> bot.Line {
  room.lines
  |> list.drop(round - 1)
  |> list.first
  |> result.unwrap(bot.Line(round, 0, 0, 0))
}

/// While reviewing a computer move or the position immediately before it,
/// offer its recorded search for a repeatable branch.
pub fn search_at(model: Model, room: Room) -> Result(bot.Report, Nil) {
  let ply = position(model, room)
  dict.get(room.reports, ply) |> result.or(dict.get(room.reports, ply + 1))
}

/// Only the seated human can change the opponent or create a branch.
pub fn controls(model: Model, room: Room) -> Bool {
  room.computer
  && room.role != "spectator"
  && model.auth != session.Unauthenticated
  && allowed(model, "move")
}

/// Prior rounds are permanently read-only, even at their last position.
pub fn archived(room: Room) -> Bool {
  room.round != room.current_round
}

/// Only seated players at the final position of the current game may vote.
pub fn can_rematch(model: Model, room: Room) -> Bool {
  allowed(model, "rematch")
  && room.ready
  && room.role != "spectator"
  && !archived(room)
  && model.cursor == None
  && frame_at(room, latest(room)).end != ""
}

/// Show the requested round even while the previous board is still on screen.
pub fn selected_round(model: Model, room: Room) -> Int {
  option.unwrap(model.replay.round, room.current_round)
}

/// Only seek on the board that belongs to the selected round.
pub fn replay_ready(model: Model, room: Room) -> Bool {
  selected_round(model, room) == room.round
}

/// Apply direct links, Back/Forward, and local controls through the same path.
/// A Modem notification for a position we just wrote must be a no-op.
pub fn restore(model: Model, replay: Replay) -> #(Model, Effect(Msg)) {
  case model.room {
    _ if replay == model.replay -> #(model, effect.none())
    Some(room) -> {
      let next = Model(..model, replay:)
      case replay_ready(next, room) {
        True -> {
          // Use the board immediately, even when returning to a live subscription.
          let next = seek(next, room)
          case model.socket_round == None && !archived(room) {
            True -> #(next, effect.none())
            False -> subscribe(next)
          }
        }
        False -> subscribe(next)
      }
    }
    None -> subscribe(Model(..model, replay:))
  }
}

fn subscribe(model: Model) -> #(Model, Effect(Msg)) {
  case model.socket_round == model.replay.round {
    True -> #(model, effect.none())
    False -> {
      let next =
        Model(
          ..model,
          socket_round: model.replay.round,
          changing: None,
          selected: "",
          motion: Still,
          online: False,
          pending: False,
          delivery: NoDelivery,
        )
      #(next, start(next))
    }
  }
}

/// Keep move numbers independent of stream sequence and seat events.
pub fn latest(room: Room) -> Int {
  list.length(room.history) - 1
}

/// Return the position under the local history cursor.
pub fn position(model: Model, room: Room) -> Int {
  case model.cursor {
    None -> latest(room)
    Some(index) -> index
  }
}

/// The room decoder requires a starting position and seeks are clamped.
pub fn frame_at(room: Room, index: Int) -> Frame {
  let assert Ok(frame) = room.history |> list.drop(index) |> list.first
  frame
}

// A link to the current last move is still a pin. Only an absent move
// follows subsequent play. Discard out-of-range moves on the matching board.
fn resolve(replay: Replay, room: Room) -> Replay {
  let end = latest(room)
  case replay.move {
    Some(n) if n < 0 || n > end -> Replay(..replay, move: None)
    _ -> replay
  }
}

fn seek(model: Model, room: Room) -> Model {
  let before = position(model, room)
  let replay = resolve(model.replay, room)
  let after = option.unwrap(replay.move, latest(room))
  let motion = case after - before {
    1 -> Forward(frame_at(room, before).board)
    -1 -> Backward(frame_at(room, before))
    0 -> model.motion
    _ -> Still
  }
  Model(..model, replay:, cursor: replay.move, selected: "", motion:)
}

fn confirms(model: Model, room: Room) -> Bool {
  case model.room, model.delivery {
    Some(old), Sending(move) if old.round == room.round -> {
      let frame = frame_at(room, latest(room))
      latest(room) == latest(old) + 1 && move == Move(frame.from, frame.to)
    }
    _, _ -> False
  }
}

// Keep the same slide on confirmation. The local landing already played,
// but capture, warning and end cues require the server's decision.
fn feedback(model: Model, room: Room) -> #(Motion, Effect(Msg)) {
  case model.room, model.cursor, model.online {
    Some(old), _, _ if old.round != room.round -> #(Still, effect.none())
    Some(old), None, True ->
      case latest(room) - latest(old) {
        1 -> {
          let frame = frame_at(room, latest(room))
          let cue = case frame.end, frame.warning, frame.captures {
            "repetition", _, _ -> "draw"
            end, _, _ if end != "" -> "finish"
            _, warning, _ if warning != "" -> "warning"
            _, _, [_, ..] -> "capture"
            _, _, _ -> "move"
          }
          let audio = case confirms(model, room), cue {
            True, "move" -> effect.none()
            True, _ -> sound(model, "confirmed-" <> cue)
            False, _ -> sound(model, cue)
          }
          #(Forward(frame_at(old, latest(old)).board), audio)
        }
        0 -> #(model.motion, effect.none())
        _ -> #(Still, effect.none())
      }
    _, Some(_), _ -> #(model.motion, effect.none())
    _, _, _ -> #(Still, effect.none())
  }
}

/// No local rule simulation. Highlights and input both use the same server list.
pub fn can_play(model: Model, room: Room) -> Bool {
  allowed(model, "move")
  && model.online
  && !model.pending
  && model.changing == None
  && !archived(room)
  && model.cursor == None
  && room.legal != []
}

fn square(model: Model, room: Room, name: String) -> #(Model, Effect(Msg)) {
  case
    can_play(model, room),
    list.contains(room.legal, Move(model.selected, name))
  {
    False, _ -> #(model, effect.none())
    True, True -> #(
      Model(
        ..model,
        selected: "",
        pending: True,
        delivery: Sending(Move(model.selected, name)),
        motion: Forward(frame_at(room, latest(room)).board),
        notice: "",
      ),
      effect.batch([
        sound(model, "move"),
        effect.from(fn(dispatch) {
          move(
            model.id,
            room.round,
            model.selected,
            name,
            latest(room),
            fn(reason) { dispatch(Status(reason)) },
          )
        }),
      ]),
    )
    True, False -> {
      let selected = case
        model.selected != name && list.any(room.legal, fn(m) { m.from == name })
      {
        True -> name
        False -> ""
      }
      let cue = case selected {
        "" -> effect.none()
        _ -> sound(model, "select")
      }
      #(Model(..model, selected:), cue)
    }
  }
}

fn send_invitation(
  model: Model,
  name: String,
  version: Int,
) -> #(Model, Effect(Msg)) {
  #(
    Model(..model, inviting: True, notice: ""),
    effect.from(fn(dispatch) {
      invite(model.id, name, member_key(model, name), version, fn(reason) {
        dispatch(InvitationResult(reason))
      })
    }),
  )
}

// A remote save can arrive while a different draft is being edited.
fn sync_draft(model: Model, room: Room) -> #(bot.Settings, Bool) {
  case model.room {
    None -> #(room.settings, False)
    Some(old) if room.settings_version == old.settings_version -> #(
      model.draft,
      model.settings_conflict,
    )
    Some(old) ->
      case
        bot.changed(model.draft, old.settings)
        && bot.changed(model.draft, room.settings)
      {
        True -> #(model.draft, True)
        False -> #(room.settings, False)
      }
  }
}

fn edit_draft(model: Model, draft: bot.Settings) -> Model {
  let conflict = case model.room {
    Some(room) if model.settings_conflict -> bot.changed(draft, room.settings)
    _ -> False
  }
  Model(..model, draft:, settings_conflict: conflict, notice: "")
}

fn submit_computer(
  model: Model,
  room: Room,
  change: Change,
) -> #(Model, Effect(Msg)) {
  let index = position(model, room)
  let frame = frame_at(room, index)
  let ready =
    controls(model, room)
    && model.online
    && replay_ready(model, room)
    && !model.settings_conflict
    && !model.pending
    && model.changing == None
  let changed = bot.changed(model.draft, room.settings)
  let command = case change, bot.encode(model.draft) {
    Save, Ok(settings) if changed ->
      Some(#("computer", [#("settings", settings)]))
    Fork, _ if frame.end == "" && !changed ->
      Some(
        #("branch", [
          #("source_round", json.int(room.round)),
          #("expected_move", json.int(index)),
        ]),
      )
    _, _ -> None
  }
  case ready, command {
    True, Some(#(action, fields)) -> {
      let body =
        json.object([
          #("round", json.int(room.current_round)),
          #("settings_version", json.int(room.settings_version)),
          ..fields
        ])
      #(
        Model(..model, changing: Some(change), notice: ""),
        effect.from(fn(dispatch) {
          computer_command(model.id, action, body, fn(error) {
            dispatch(ComputerResult(change, error))
          })
        }),
      )
    }
    _, _ -> #(model, effect.none())
  }
}

/// Apply user actions and authenticated snapshots without changing past frames.
pub fn update(model: Model, msg: Msg) -> #(Model, Effect(Msg)) {
  case msg {
    Edit(field, value) -> {
      let editable = case model.room {
        None -> model.opponent == Computer && can_choose(model, Computer)
        Some(room) -> controls(model, room)
      }
      case editable && model.changing == None && !model.pending {
        True -> #(
          edit_draft(model, bot.edit(model.draft, field, value)),
          effect.none(),
        )
        False -> #(model, effect.none())
      }
    }
    ToggleTuning -> #(
      Model(..model, tuning_open: !model.tuning_open),
      effect.none(),
    )
    LoadSearch ->
      case model.room {
        Some(room) if model.changing == None && !model.pending ->
          case controls(model, room), search_at(model, room) {
            True, Ok(report) -> #(
              edit_draft(model, bot.repeat(report)),
              effect.none(),
            )
            _, _ -> #(model, effect.none())
          }
        _ -> #(model, effect.none())
      }
    KeepDraft if model.changing == None -> #(
      Model(..model, settings_conflict: False, notice: ""),
      effect.none(),
    )
    KeepDraft -> #(model, effect.none())
    ResetDraft ->
      case model.room {
        Some(room) if model.changing == None -> #(
          edit_draft(model, room.settings),
          effect.none(),
        )
        _ -> #(model, effect.none())
      }
    SubmitComputer(change) ->
      case model.room {
        Some(room) -> submit_computer(model, room, change)
        None -> #(model, effect.none())
      }
    ComputerResult(change, error) -> {
      let next = Model(..model, changing: None, notice: error)
      case model.changing, model.room, change, error {
        None, _, _, _ -> #(model, effect.none())
        Some(Fork), Some(_), Fork, "" -> restore(next, routes.latest)
        _, _, _, _ -> #(next, effect.none())
      }
    }
    Seek(_) if model.changing == Some(Fork) -> #(model, effect.none())
    ChooseRound(_) | Live | Rematch(_) if model.changing != None -> #(
      model,
      effect.none(),
    )
    ChooseRound(number) ->
      case model.room {
        Some(room) if number > 0 && number < room.current_round ->
          restore(model, Replay(Some(number), None))
        Some(room) if number == room.current_round ->
          restore(model, routes.latest)
        _ -> #(model, effect.none())
      }
    Rematch(action) ->
      case model.room, model.online, model.pending {
        Some(room), True, False ->
          case can_rematch(model, room) {
            True -> #(
              Model(..model, pending: True, notice: ""),
              effect.from(fn(dispatch) {
                rematch(
                  model.id,
                  room.round,
                  room.rematch_version,
                  action,
                  fn(reason) { dispatch(Status(reason)) },
                )
              }),
            )
            False -> #(model, effect.none())
          }
        _, _, _ -> #(model, effect.none())
      }
    ToggleRules -> #(
      Model(..model, rules_open: !model.rules_open),
      effect.none(),
    )
    ShowLinks(open) -> #(Model(..model, links_open: open), effect.none())
    ToggleSound -> #(
      Model(..model, sound: !model.sound),
      effect.from(fn(_) { set_sound(!model.sound) }),
    )
    PickSide(side) -> #(Model(..model, side:), sound(model, "select"))
    RetryMembers -> #(Model(..model, members: Unloaded), effect.none())
    Status("invalid invitation") | InvitationResult("invalid invitation") -> #(
      Model(
        ..model,
        opponent: PlayerLink,
        members: Unloaded,
        pending: False,
        inviting: False,
        notice: "That member is no longer available. Choose another player.",
      ),
      effect.none(),
    )
    Members(id, raw) if model.id == id && model.members != Unloaded -> {
      let members = case json.parse(raw, decode.list(member_decoder())) {
        Ok(options) -> Available(options)
        Error(_) -> Unavailable
      }
      let next = Model(..model, members:)
      let name = selected_member(model)
      case name != "" && member_key(next, name) != member_key(model, name) {
        True -> #(
          Model(
            ..next,
            opponent: PlayerLink,
            notice: "That member is no longer available. Choose another player.",
          ),
          effect.none(),
        )
        False -> #(next, effect.none())
      }
    }
    Members(_, _) -> #(model, effect.none())
    PickOpponent(opponent) ->
      case can_choose(model, opponent) {
        True -> #(Model(..model, opponent:, notice: ""), effect.none())
        False -> #(model, effect.none())
      }
    Invite | Withdraw -> {
      let name = selected_member(model)
      case
        model.room,
        can_invite(model) && model.online && !model.inviting,
        msg
      {
        Some(room), True, Invite if room.invite != "" && name != "" ->
          send_invitation(model, name, 0)
        Some(room), True, Withdraw if room.invited_member != "" ->
          send_invitation(model, "", room.invite_version)
        _, _, _ -> #(model, effect.none())
      }
    }
    InvitationResult(reason) -> #(
      Model(..model, inviting: False, notice: reason, opponent: case reason {
        "" -> PlayerLink
        _ -> model.opponent
      }),
      effect.none(),
    )
    Create ->
      case
        model.pending
        || model.id != ""
        || !can_choose(model, model.opponent)
        || {
          model.opponent == Computer && result.is_error(bot.encode(model.draft))
        }
      {
        True -> #(model, effect.none())
        False -> #(
          Model(..model, pending: True, notice: ""),
          effect.batch([
            sound(model, "select"),
            effect.from(fn(dispatch) {
              create(
                create_body(model),
                fn(id, ok) { dispatch(Created(id, ok)) },
                fn(reason) { dispatch(Status(reason)) },
              )
            }),
          ]),
        )
      }
    SignIn | Created(_, _) -> #(model, effect.none())
    RetryConnection -> {
      let next = Model(..model, notice: "")
      #(next, start(next))
    }
    Join if model.challenge_link && model.auth == session.Unauthenticated -> #(
      model,
      effect.none(),
    )
    Join -> {
      let next = Model(..model, invited: False, notice: "")
      #(next, effect.batch([sound(model, "select"), start(next)]))
    }
    Status("invalid round") if model.socket_round != None ->
      restore(model, routes.latest)
    Status("closed") | Status("private") -> {
      let reason = case msg, model.auth {
        Status("closed"), _ -> "This game has been closed."
        _, session.Authenticated(_) ->
          "This game is private. Check Games for your invitation or use the account you joined with."
        _, _ ->
          "This game is private. Sign in with your player account or use the browser you joined as a guest."
      }
      #(
        Model(
          ..init_at(model.id, None, model.replay),
          auth: model.auth,
          notice: reason,
        ),
        effect.none(),
      )
    }
    Status(reason) -> #(
      Model(
        ..model,
        online: False,
        pending: False,
        delivery: case model.delivery {
          Sending(_) -> NoDelivery
          other -> other
        },
        motion: Still,
        selected: "",
        notice: reason,
      ),
      effect.none(),
    )
    Snapshot(raw) -> {
      let #(ok, result) = case json.parse(raw, room_decoder()) {
        Ok(Room(history: [_, ..], ..) as room) -> #(True, received(model, room))
        _ -> #(False, update(model, Status("Could not read the game.")))
      }
      let #(next, effect) = result
      case ok && { model.online || !next.online } {
        True -> #(next, effect)
        False -> #(
          next,
          effect.batch([
            effect,
            effect.from(fn(_) { board_decoded(model.id, ok) }),
          ]),
        )
      }
    }
    Receipt(round, ply) -> {
      let delivery = case model.room, model.delivery {
        Some(room), Saved if !room.computer && room.round == round ->
          case ply == latest(room) {
            True -> Delivered
            False -> Saved
          }
        _, state -> state
      }
      #(Model(..model, delivery:), effect.none())
    }
    Square(name) ->
      case model.room {
        Some(room) -> square(model, room, name)
        None -> #(model, effect.none())
      }
    Live -> restore(model, routes.latest)
    Seek(index) ->
      case model.room {
        None -> #(model, effect.none())
        Some(room) -> {
          let end = latest(room)
          case replay_ready(model, room) {
            False -> #(model, effect.none())
            True if index < end ->
              restore(model, Replay(Some(room.round), Some(int.max(0, index))))
            True if room.round != room.current_round ->
              restore(model, Replay(Some(room.round), None))
            True -> restore(model, routes.latest)
          }
        }
      }
    Copy(kind, token) -> #(
      model,
      effect.from(fn(dispatch) {
        copy_link(kind, token, fn(value) { dispatch(Copied(value)) })
      }),
    )
    Copied(kind) -> #(Model(..model, copied: kind), effect.none())
  }
}

// A receipt means the opponent's browser decoded this live position. It
// makes no claim that the person is looking at it or has left the timeline.
fn receipt(id: String, room: Room) -> Effect(Msg) {
  let ply = latest(room)
  case room.computer || archived(room) || room.role == "spectator" || ply < 1 {
    True -> effect.none()
    False ->
      case frame_at(room, ply - 1).turn == room.role {
        True -> effect.none()
        False -> effect.from(fn(_) { acknowledge(id, room.round, ply) })
      }
  }
}

// The journal only appends moves. A delayed or superseded board must never
// shorten the timeline or clear a move intended for a different round.
fn matches_subscription(model: Model, room: Room) -> Bool {
  let requested = option.unwrap(model.socket_round, room.current_round)
  case model.room {
    _ if room.round != requested -> False
    Some(old) if room.current_round < old.current_round -> False
    Some(old) if room.round == old.round -> latest(room) >= latest(old)
    _ -> True
  }
}

fn received(model: Model, room: Room) -> #(Model, Effect(Msg)) {
  case matches_subscription(model, room), model.room {
    False, _ -> #(model, effect.none())
    // A rematch on a live socket must not pull a reviewer off the board.
    True, Some(old)
      if model.socket_round == None
      && old.round == old.current_round
      && old.round < room.round
      && model.replay != routes.latest
      && model.changing != Some(Fork)
    -> {
      let pinned =
        Room(
          ..old,
          current_round: room.current_round,
          lines: room.lines,
          legal: [],
        )
      subscribe(
        Model(
          ..model,
          room: Some(pinned),
          replay: Replay(Some(old.round), model.replay.move),
        ),
      )
    }
    _, _ -> {
      let #(motion, cue) = feedback(model, room)
      let changed = case model.room {
        Some(old) ->
          old.round != room.round
          || latest(room) != latest(old)
          || old.rematch_version != room.rematch_version
        None -> True
      }
      // The live socket can deliver our branch before the POST returns.
      let replay = case model.changing, model.room {
        Some(Fork), Some(old) if room.round > old.current_round -> routes.latest
        _, _ -> resolve(model.replay, room)
      }
      let selected = case changed {
        True -> ""
        False -> model.selected
      }
      let delivery = case model.room {
        Some(old) if room.round == old.round ->
          case latest(room) == latest(old), confirms(model, room) {
            True, _ -> model.delivery
            False, True if !room.computer -> Saved
            False, _ -> NoDelivery
          }
        _ -> NoDelivery
      }
      let #(draft, settings_conflict) = sync_draft(model, room)
      #(
        Model(
          ..model,
          room: Some(room),
          draft:,
          settings_conflict:,
          replay:,
          links_open: case model.room {
            Some(old) if room.watch != "" && room.watch == old.watch ->
              model.links_open
            _ -> False
          },
          online: True,
          notice: "",
          pending: model.pending && !changed,
          delivery:,
          selected:,
          cursor: replay.move,
          motion:,
        ),
        effect.batch([cue, receipt(model.id, room)]),
      )
    }
  }
}
