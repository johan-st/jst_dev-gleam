//// One authorized view per route. Never retain another room's messages.

import gleam/dynamic/decode.{type Decoder}
import gleam/json.{type Json}
import gleam/list
import gleam/string
import lustre/effect.{type Effect}

pub type Status {
  Loading
  Online
  Offline
  Denied
}

pub type Room {
  Room(id: String, name: String, status: String)
}

pub type Post {
  Post(
    seq: String,
    text: String,
    mine: Bool,
    at: Int,
    name: String,
    role: String,
  )
}

pub type Model {
  Model(
    room: String,
    status: Status,
    rooms: List(Room),
    posts: List(Post),
    can_request: Bool,
    can_send: Bool,
    can_close: Bool,
    draft: String,
    pending: String,
    typing: Bool,
    error: String,
    confirming: Bool,
    expanded: Bool,
    unread: Int,
    initialized: Bool,
  )
}

pub type Msg {
  Toggle
  Frame(String)
  Changed(String)
  Submit
  Respond
  ConfirmClose
  CancelClose
  Close
  Report(String)
  Requested(String, Bool)
}

@external(javascript, "./chat.ffi.mjs", "connect")
fn connect(
  id: String,
  receive: fn(String) -> Nil,
  created: fn(String, Bool) -> Nil,
) -> Nil

@external(javascript, "./chat.ffi.mjs", "leave")
fn leave() -> Nil

@external(javascript, "./chat.ffi.mjs", "command")
fn command(kind: String, text: String) -> Nil

/// Format broker time using the browser’s local clock.
@external(javascript, "./chat.ffi.mjs", "clock")
pub fn clock(ms: Int) -> String

/// Initialize a fresh directory or a room with no data from the previous identity.
pub fn init(room: String) -> Model {
  Model(
    room,
    Loading,
    [],
    [],
    False,
    False,
    False,
    "",
    "",
    False,
    "",
    False,
    False,
    0,
    False,
  )
}

/// Open exactly one chat socket, only while a chat view is mounted.
pub fn start(room: String) -> Effect(Msg) {
  effect.from(fn(dispatch) {
    connect(room, fn(raw) { dispatch(Frame(raw)) }, fn(id, ok) {
      dispatch(Requested(id, ok))
    })
  })
}

/// Cancel reconnects and any pending callbacks when leaving chat.
pub fn stop() -> Effect(Msg) {
  effect.from(fn(_) { leave() })
}

fn room_decoder() -> Decoder(Room) {
  use id <- decode.field("id", decode.string)
  use name <- decode.field("name", decode.string)
  use status <- decode.field("status", decode.string)
  decode.success(Room(id, name, status))
}

fn post_decoder() -> Decoder(Post) {
  use seq <- decode.field("seq", decode.string)
  use text <- decode.field("text", decode.string)
  use mine <- decode.field("mine", decode.bool)
  use at <- decode.field("at", decode.int)
  use name <- decode.optional_field("name", "", decode.string)
  use role <- decode.optional_field("role", "", decode.string)
  decode.success(Post(seq, text, mine, at, name, role))
}

fn reduce(m: Model) -> Decoder(Model) {
  use kind <- decode.field("kind", decode.string)
  use cutoff <- decode.optional_field("cutoff", 0, decode.int)
  let m = case cutoff > 0 {
    True -> Model(..m, posts: list.filter(m.posts, fn(p) { p.at > cutoff }))
    False -> m
  }
  case kind {
    "ready" | "update" -> {
      use rooms <- decode.optional_field(
        "rooms",
        [],
        decode.list(room_decoder()),
      )
      use posts <- decode.optional_field(
        "messages",
        [],
        decode.list(post_decoder()),
      )
      use reset <- decode.optional_field("reset", False, decode.bool)
      use can_request <- decode.optional_field(
        "can_request",
        False,
        decode.bool,
      )
      use can_send <- decode.optional_field("can_send", False, decode.bool)
      use can_close <- decode.optional_field("can_close", False, decode.bool)
      let previous = case kind {
        "ready" -> []
        _ -> m.rooms
      }
      let rooms =
        list.fold(rooms, previous, fn(acc, r) {
          [r, ..list.filter(acc, fn(old) { old.id != r.id })]
        })
      let old = case reset {
        True -> []
        False -> m.posts
      }
      let messages =
        list.fold(posts, old, fn(acc, p) {
          case list.any(acc, fn(old) { old.seq == p.seq }) {
            True -> acc
            False -> [p, ..acc]
          }
        })
      // Count only new replies, never history, our own sends or repeated frames.
      let unread = case
        m.expanded || !m.initialized || !string.starts_with(m.room, "game-")
      {
        True -> 0
        False ->
          list.fold(posts, m.unread, fn(n, p) {
            case p.mine || list.any(m.posts, fn(old) { old.seq == p.seq }) {
              True -> n
              False -> n + 1
            }
          })
      }
      let typing =
        m.typing
        && !list.any(posts, fn(p) { !p.mine })
        && list.any(rooms, fn(r) { r.status == "open" })
      decode.success(
        Model(
          ..m,
          status: Online,
          initialized: True,
          unread:,
          rooms:,
          posts: list.take(messages, 50),
          can_request:,
          can_send:,
          can_close:,
          typing:,
        ),
      )
    }
    "remove" -> {
      use id <- decode.field("id", decode.string)
      decode.success(
        Model(..m, rooms: list.filter(m.rooms, fn(r) { r.id != id })),
      )
    }
    "typing" -> decode.success(Model(..m, typing: True))
    "idle" -> decode.success(Model(..m, typing: False))
    "offline" ->
      decode.success(Model(..m, status: Offline, pending: "", typing: False))
    "denied" -> decode.success(Model(..init(m.room), status: Denied))
    "error" -> {
      use error <- decode.field("error", decode.string)
      decode.success(Model(..m, error:, pending: ""))
    }
    "ack" -> {
      let draft = case m.pending == m.draft {
        True -> ""
        False -> m.draft
      }
      decode.success(
        Model(..m, pending: "", draft:, confirming: False, error: ""),
      )
    }
    _ -> decode.success(m)
  }
}

/// Reduce one server frame. A stale or malformed room frame cannot replace this view.
pub fn receive(m: Model, raw: String) -> Model {
  case json.parse(raw, reduce(m)) {
    Ok(next) ->
      case
        next.room != "" && list.any(next.rooms, fn(r) { r.id != next.room })
      {
        True -> m
        False -> next
      }
    Error(_) -> Model(..m, error: "Unable to read a chat update.")
  }
}

/// Allow Enter and the shared submit button under identical conditions.
pub fn can_submit(m: Model) -> Bool {
  let text = string.trim(m.draft)
  let allowed = case m.room {
    "" -> m.can_request && string.byte_size(text) <= 120
    _ -> m.can_send && string.byte_size(text) <= 4096
  }
  allowed && m.status == Online && m.pending == "" && text != ""
}

fn send(kind: String, text: String) -> Effect(Msg) {
  effect.from(fn(_) { command(kind, text) })
}

/// Keep the draft until the server confirms the commit.
pub fn update(m: Model, msg: Msg) -> #(Model, Effect(Msg)) {
  case msg {
    Toggle -> #(Model(..m, expanded: !m.expanded, unread: 0), effect.none())
    Frame(raw) -> #(receive(m, raw), effect.none())
    Changed(text) -> {
      let pulse = case
        m.can_send
        && m.status == Online
        && string.trim(text) != ""
        && !string.starts_with(m.room, "game-")
      {
        True -> send("typing", "")
        False -> effect.none()
      }
      #(Model(..m, draft: text, error: ""), pulse)
    }
    Submit ->
      case can_submit(m) {
        False -> #(m, effect.none())
        True -> {
          let kind = case m.room {
            "" -> "request"
            _ -> "send"
          }
          #(
            Model(..m, pending: m.draft, error: ""),
            send(kind, string.trim(m.draft)),
          )
        }
      }
    ConfirmClose -> #(Model(..m, confirming: True), effect.none())
    CancelClose -> #(Model(..m, confirming: False), effect.none())
    Close | Respond ->
      case m.pending == "" && m.status == Online {
        True -> {
          let kind = case msg {
            Close -> "close"
            _ -> "respond"
          }
          #(Model(..m, pending: kind, error: ""), send(kind, ""))
        }
        False -> #(m, effect.none())
      }
    Report(_) | Requested(_, _) -> #(m, effect.none())
  }
}

pub type TimeMsg {
  TimeMsg(unix_milli: Int, fly_app_name: String, fly_region: String)
}

pub fn decoder_time_msg() -> Decoder(TimeMsg) {
  use unix_milli <- decode.field("unixMilli", decode.int)
  use fly_app_name <- decode.field("fly_app_name", decode.string)
  use fly_region <- decode.field("fly_region", decode.string)
  decode.success(TimeMsg(unix_milli:, fly_app_name:, fly_region:))
}

pub fn encoder_time_msg(time_msg: TimeMsg) -> Json {
  case time_msg {
    TimeMsg(unix_milli, fly_app_name, fly_region) -> {
      json.object([
        #("unixMilli", json.int(unix_milli)),
        #("fly_app_name", json.string(fly_app_name)),
        #("fly_region", json.string(fly_region)),
      ])
    }
  }
}
