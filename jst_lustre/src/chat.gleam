//// One authorized view per route. Never retain another room's messages.

import gleam/dynamic.{type Dynamic}
import gleam/dynamic/decode.{type Decoder}
import gleam/int
import gleam/json.{type Json}
import gleam/list
import gleam/option.{type Option, None, Some}
import gleam/string
import lustre/effect.{type Effect}

pub type Status {
  Loading
  Online
  Offline
  Denied
}

pub type Activity {
  Activity(name: String, action: String, at: Int)
}

pub type Room {
  Room(
    id: String,
    name: String,
    status: String,
    preview: String,
    at: Int,
    unread: Int,
    peer: String,
    seen: String,
    first: String,
    muted: Bool,
    archived: Bool,
    blocked: Bool,
    reopen: Bool,
    transfer: String,
    kind: String,
    participants: List(String),
    activity: List(Activity),
    can_leave: Bool,
    can_block: Bool,
    invite_slots: Int,
    notification: String,
    can_notify: Bool,
    actors: List(String),
    draft_scope: String,
  )
}

pub type Reaction {
  Reaction(name: String, emoji: String, mine: Bool)
}

pub type Reply {
  Reply(seq: String, name: String, text: String, at: Int, deleted: Bool)
}

const no_reply = Reply("", "", "", 0, False)

pub type Details {
  Details(
    edited: Bool,
    revision: String,
    edited_at: Int,
    deleted: Bool,
    reaction: String,
    other: String,
    actor: String,
    reactions: List(Reaction),
    reply: Reply,
    file: Bool,
    image: Bool,
  )
}

/// Metadata for a plain message in the UI catalog.
pub const plain = Details(
  False,
  "",
  0,
  False,
  "",
  "",
  "",
  [],
  no_reply,
  False,
  False,
)

pub type Version {
  Version(text: String, at: Int)
}

pub type History {
  History(seq: String, revision: String, versions: List(Version), next: String)
}

const no_history = History("", "", [], "")

pub type Post {
  Post(
    seq: String,
    text: String,
    mine: Bool,
    at: Int,
    name: String,
    role: String,
    id: String,
    details: Details,
  )
}

/// An unavailable original requires explicit consent to send without a link.
pub type Delivery {
  Sending
  Unconfirmed
  MissingOriginal
}

pub type Outgoing {
  Outgoing(id: String, text: String, delivery: Delivery, target: String)
}

pub type Draft {
  Draft(text: String, outbox: List(Outgoing), target: String)
}

/// Leave the displayed conversation behind. Keep only the user's unsent work.
pub fn save_draft(m: Model) -> Draft {
  Draft(
    m.draft,
    list.map(m.outbox, fn(o) {
      case o.delivery {
        Sending -> Outgoing(..o, delivery: Unconfirmed)
        _ -> o
      }
    }),
    m.reply_to,
  )
}

pub type Attachment {
  Empty
  Chosen(Selection)
}

pub type Selection {
  Selection(
    file: Dynamic,
    name: String,
    bytes: Int,
    resized_from: Int,
    id: String,
    preview: String,
    state: FileState,
  )
}

pub type FileState {
  Inspecting
  FileReady
  Rejected(String)
  Uploading
  UploadFailed(String)
}

pub type Member {
  Member(username: String, key: String)
}

pub type Model {
  Model(
    room: String,
    status: Status,
    rooms: List(Room),
    posts: List(Post),
    can_request: Bool,
    can_invite: Bool,
    picker: String,
    members: Option(List(Member)),
    selected_members: List(String),
    filter: String,
    can_send: Bool,
    can_close: Bool,
    draft: String,
    reply_to: String,
    away: Bool,
    locate: String,
    pending: String,
    typers: List(#(String, String)),
    error: String,
    confirming: Bool,
    unread: Int,
    initialized: Bool,
    outbox: List(Outgoing),
    presence: String,
    more: Bool,
    first: String,
    options: Bool,
    search: String,
    selected: String,
    editor: String,
    editing: Bool,
    deleting: Bool,
    archived: Bool,
    blocking: Bool,
    copied: Bool,
    history: History,
    attachment: Attachment,
  )
}

pub type Msg {
  Frame(String)
  NewChat
  NotifyAgain
  CancelNew
  FilterMembers(String)
  ChooseMember(String, Bool)
  Invite
  Answer(String, Bool)
  Changed(String)
  Submit
  Options
  Emoji(String)
  Pick(Dynamic, String, Int)
  Inspected(Selection)
  CancelFile
  Upload
  Uploaded(String, Int)
  ShowArchived
  Search(String)
  Select(String)
  Change(String, String, String)
  ReplyTo(String)
  Original(String)
  RestoreRoom
  Latest
  HideHistory
  Edit(Post)
  EditText(String)
  SaveEdit
  CancelEdit
  Delete
  Block
  Copy(Post)
  Copied(String, Bool)
  Retry(String)
  Discard(String)
  Respond
  ConfirmClose
  CancelClose
  Close
  Report(String)
  Requested(String, String)
  Leave
  Left(String, Bool)
}

@external(javascript, "./chat.ffi.mjs", "connect")
fn connect(
  id: String,
  token: String,
  receive: fn(String) -> Nil,
  created: fn(String, String) -> Nil,
) -> Nil

@external(javascript, "./chat.ffi.mjs", "leave")
fn leave(id: String) -> Nil

@external(javascript, "./chat.ffi.mjs", "leaveChat")
fn leave_chat(id: String, done: fn(Bool) -> Nil) -> Nil

@external(javascript, "./chat.ffi.mjs", "command")
fn command(kind: String, text: String, id: String, target: String) -> Nil

@external(javascript, "./app.ffi.mjs", "clipboard_copy")
fn copy(text: String, done: fn(Bool) -> Nil) -> Nil

@external(javascript, "./image.ffi.mjs", "prepareImage")
fn prepare_image(
  file: Dynamic,
  max_bytes: Int,
  max_side: Int,
  done: fn(Dynamic, Int, String, Bool, String) -> Nil,
) -> Nil

@external(javascript, "./chat.ffi.mjs", "focusActions")
fn focus_actions(room: String, seq: String, open: Bool) -> Nil

@external(javascript, "./chat.ffi.mjs", "focusComposer")
fn focus_composer(room: String, latest: Bool) -> Nil

@external(javascript, "./chat.ffi.mjs", "upload")
fn upload(room: String, id: String, file: Dynamic, done: fn(Int) -> Nil) -> Nil

@external(javascript, "./chat.ffi.mjs", "jump")
fn jump(seq: String) -> Nil

@external(javascript, "./chat.ffi.mjs", "saveDraft")
fn persist_draft(room: String, text: String, target: String) -> Nil

@external(javascript, "./chat.ffi.mjs", "clearDrafts")
fn clear_drafts() -> Nil

/// Discard tab-scoped drafts on account or permission changes.
pub fn forget_drafts() -> Effect(Msg) {
  effect.from(fn(_) { clear_drafts() })
}

@external(javascript, "./chat.ffi.mjs", "messageID")
fn message_id() -> String

/// Format broker time using the browser’s local clock.
@external(javascript, "./chat.ffi.mjs", "clock")
pub fn clock(ms: Int) -> String

/// Render a local calendar label alongside inbox times.
@external(javascript, "./chat.ffi.mjs", "date")
pub fn date(ms: Int) -> String

/// Unclaimed requests count once, independently of any private activity.
pub fn attention(rooms: List(Room)) -> Int {
  list.fold(rooms, 0, fn(total, r) {
    case r.status {
      "request" | "invited" -> total + 1
      _ if r.archived || r.muted -> total
      _ -> total + r.unread
    }
  })
}

/// Initialize a fresh directory or a room with no data from the previous identity.
pub fn init(room: String) -> Model {
  Model(
    room: room,
    status: Loading,
    rooms: [],
    posts: [],
    can_request: False,
    can_invite: False,
    picker: "",
    members: None,
    selected_members: [],
    filter: "",
    can_send: False,
    can_close: False,
    draft: "",
    reply_to: "",
    away: False,
    locate: "",
    pending: "",
    typers: [],
    error: "",
    confirming: False,
    unread: 0,
    initialized: False,
    outbox: [],
    presence: "",
    more: False,
    first: "",
    options: False,
    search: "",
    selected: "",
    editor: "",
    editing: False,
    deleting: False,
    archived: False,
    blocking: False,
    copied: False,
    history: no_history,
    attachment: Empty,
  )
}

/// Keep one inbox per identity and a separate active room.
pub fn start(room: String) -> Effect(Msg) {
  open_room(room, "")
}

/// Redeem an invitation only after the site has established an account.
pub fn open_room(room: String, token: String) -> Effect(Msg) {
  effect.from(fn(dispatch) {
    connect(room, token, fn(raw) { dispatch(Frame(raw)) }, fn(id, operation) {
      dispatch(Requested(id, operation))
    })
  })
}

/// Cancel reconnects and any pending callbacks when leaving chat.
pub fn stop() -> Effect(Msg) {
  effect.from(fn(_) { leave("room") })
}

/// Stop private activity on sign-out or scope changes.
pub fn disconnect() -> Effect(Msg) {
  effect.from(fn(_) {
    clear_drafts()
    leave("room")
    leave("")
  })
}

fn activity_decoder() -> Decoder(Activity) {
  use name <- decode.field("name", decode.string)
  use action <- decode.field("action", decode.string)
  use at <- decode.field("at", decode.int)
  decode.success(Activity(name, action, at))
}

fn room_decoder() -> Decoder(Room) {
  use id <- decode.field("id", decode.string)
  use name <- decode.field("name", decode.string)
  use status <- decode.field("status", decode.string)
  use preview <- decode.optional_field("preview", "", decode.string)
  use at <- decode.optional_field("at", 0, decode.int)
  use unread <- decode.optional_field("unread", 0, decode.int)
  use peer <- decode.optional_field("peer", "", decode.string)
  use seen <- decode.optional_field("seen", "", decode.string)
  use first <- decode.optional_field("first", "", decode.string)
  use muted <- decode.optional_field("muted", False, decode.bool)
  use archived <- decode.optional_field("archived", False, decode.bool)
  use blocked <- decode.optional_field("blocked", False, decode.bool)
  use reopen <- decode.optional_field("reopen", False, decode.bool)
  use transfer <- decode.optional_field("transfer", "", decode.string)
  use kind <- decode.optional_field("kind", "", decode.string)
  use participants <- decode.optional_field(
    "participants",
    [],
    decode.list(decode.string),
  )
  use activity <- decode.optional_field(
    "activity",
    [],
    decode.list(activity_decoder()),
  )
  use can_leave <- decode.optional_field("can_leave", False, decode.bool)
  use can_block <- decode.optional_field("can_block", kind == "", decode.bool)
  use invite_slots <- decode.optional_field("invite_slots", 0, decode.int)
  use notification <- decode.optional_field("notification", "", decode.string)
  use can_notify <- decode.optional_field("can_notify", False, decode.bool)
  use actors <- decode.optional_field("actors", [], decode.list(decode.string))
  use draft_scope <- decode.optional_field("draft_scope", "", decode.string)
  decode.success(Room(
    id,
    name,
    status,
    preview,
    at,
    unread,
    peer,
    seen,
    first,
    muted,
    archived,
    blocked,
    reopen,
    transfer,
    kind,
    participants,
    activity,
    can_leave,
    can_block,
    invite_slots,
    notification,
    can_notify,
    actors,
    draft_scope,
  ))
}

fn reaction_decoder() -> Decoder(Reaction) {
  use name <- decode.field("name", decode.string)
  use emoji <- decode.field("emoji", decode.string)
  use mine <- decode.optional_field("mine", False, decode.bool)
  decode.success(Reaction(name, emoji, mine))
}

fn post_decoder() -> Decoder(Post) {
  use seq <- decode.field("seq", decode.string)
  use text <- decode.field("text", decode.string)
  use mine <- decode.field("mine", decode.bool)
  use at <- decode.field("at", decode.int)
  use name <- decode.optional_field("name", "", decode.string)
  use role <- decode.optional_field("role", "", decode.string)
  use id <- decode.optional_field("id", "", decode.string)
  use revision <- decode.optional_field("revision", "", decode.string)
  use edited_at <- decode.optional_field("edited_at", 0, decode.int)
  use deleted <- decode.optional_field("deleted", False, decode.bool)
  use edited <- decode.optional_field("edited", False, decode.bool)
  use reaction <- decode.optional_field("reaction", "", decode.string)
  use other <- decode.optional_field("other", "", decode.string)
  use actor <- decode.optional_field("actor", "", decode.string)
  use reactions <- decode.optional_field(
    "reactions",
    [],
    decode.list(reaction_decoder()),
  )
  use reply_to <- decode.optional_field("reply_to", "", decode.string)
  use reply_name <- decode.optional_field("reply_name", "", decode.string)
  use reply_text <- decode.optional_field("reply_text", "", decode.string)
  use reply_at <- decode.optional_field("reply_at", 0, decode.int)
  use reply_deleted <- decode.optional_field(
    "reply_deleted",
    False,
    decode.bool,
  )
  use file <- decode.optional_field("file", False, decode.bool)
  use image <- decode.optional_field("image", False, decode.bool)
  decode.success(Post(
    seq,
    text,
    mine,
    at,
    name,
    role,
    id,
    Details(
      edited,
      revision,
      edited_at,
      deleted,
      reaction,
      other,
      actor,
      reactions,
      Reply(reply_to, reply_name, reply_text, reply_at, reply_deleted),
      file,
      image,
    ),
  ))
}

fn version_decoder() -> Decoder(Version) {
  use text <- decode.field("text", decode.string)
  use at <- decode.field("at", decode.int)
  decode.success(Version(text, at))
}

// A room reset may remove a post, replace its text or leave a tombstone.
// Do not keep a detached editor or an older version of the post on screen.
fn reconcile(m: Model) -> Model {
  // A deleted target must never trap the draft in a permanent retry loop.
  let m = case
    m.reply_to != ""
    && list.any(m.posts, fn(p) { p.seq == m.reply_to && p.details.deleted })
  {
    True ->
      Model(
        ..m,
        reply_to: "",
        error: "Original message deleted. Your draft is still here.",
      )
    False -> m
  }
  let m = case
    m.selected != ""
    && {
      { !m.can_send && { m.editing || m.deleting } }
      || !list.any(m.posts, fn(p) { p.seq == m.selected && !p.details.deleted })
    }
  {
    True ->
      Model(
        ..m,
        selected: "",
        editor: "",
        editing: False,
        deleting: False,
        copied: False,
      )
    False -> m
  }
  case
    m.history.seq != ""
    && !list.any(m.posts, fn(p) {
      p.seq == m.history.seq
      && !p.details.deleted
      && p.details.revision == m.history.revision
    })
  {
    True -> Model(..m, history: no_history)
    False -> m
  }
}

fn member_decoder() -> Decoder(Member) {
  use name <- decode.field("username", decode.string)
  use key <- decode.field("key", decode.string)
  decode.success(Member(name, key))
}

/// Drop directory results and selections as soon as the picker closes.
pub fn reset_picker(m: Model) -> Model {
  Model(..m, picker: "", members: None, selected_members: [], filter: "")
}

fn request_error(action: String, status: Int) -> String {
  case action, status {
    _, 401 -> "Sign in again to continue."
    "accept-invite", _ | "decline-invite", _
      if status == 403 || status == 404 || status == 409
    -> "This invitation is no longer available. Check All chats for updates."
    "accept-invite", 429 | "decline-invite", 429 ->
      "Please wait a moment before responding to another invitation."
    _, 429 -> "Please wait a minute and try again."
    "request", 400 -> "Use a shorter name or leave it blank."
    "request", 403 -> "This account can’t start a guest chat."
    "request", _ ->
      "Couldn’t confirm the request. Check All chats before trying again."
    "members", 403 | "room-members", 403 ->
      "You can’t invite people with this account."
    "members", _ | "room-members", _ ->
      "Couldn’t load the list of people. Try again."
    "threads", _ | "invite", _ if status == 400 || status == 409 ->
      "The list of available people changed. Reload the list and choose again."
    "threads", 403 | "invite", 403 ->
      "You can’t send invitations with this account."
    "threads", _ ->
      "Couldn’t confirm the new chat. Check All chats before trying again."
    "invite", _ ->
      "Couldn’t confirm the invitation. Check the participant list before trying again."
    "accept-invite", _ ->
      "Couldn’t confirm that you joined. Check All chats before trying again."
    "decline-invite", _ -> "Couldn’t decline the invitation. Try again."
    "retry-notification", 403 | "retry-notification", 409 ->
      "The chat changed. Check whether someone has joined before notifying again."
    "retry-notification", _ ->
      "Couldn’t confirm the notification. Check the chat before retrying."
    _, _ -> "Couldn’t complete that action. Try again."
  }
}

fn reduce(m: Model) -> Decoder(Model) {
  use kind <- decode.field("kind", decode.string)
  use cutoff <- decode.optional_field("cutoff", 0, decode.int)
  let m = case cutoff > 0 {
    True -> {
      let retained = list.filter(m.posts, fn(p) { p.at > cutoff })
      Model(
        ..m,
        posts: list.map(retained, fn(p) {
          let ref = p.details.reply
          case ref.at != 0 && ref.at <= cutoff {
            True ->
              Post(
                ..p,
                details: Details(
                  ..p.details,
                  reply: Reply(..no_reply, seq: ref.seq),
                ),
              )
            False -> p
          }
        }),
      )
    }
    False -> m
  }
  case kind {
    "request_error" -> {
      use id <- decode.field("id", decode.string)
      use action <- decode.field("action", decode.string)
      use status <- decode.field("status", decode.int)
      case m.pending == id && id != "" {
        False -> decode.success(m)
        True -> {
          let next = case action {
            "invite" | "threads" if status == 400 || status == 409 ->
              Model(..m, members: None, selected_members: [], filter: "")
            _ -> m
          }
          decode.success(
            Model(..next, pending: "", error: request_error(action, status)),
          )
        }
      }
    }
    "members" -> {
      use id <- decode.field("id", decode.string)
      use members <- decode.field("members", decode.list(member_decoder()))
      case id == m.picker {
        True -> decode.success(Model(..m, members: Some(members), pending: ""))
        False -> decode.success(m)
      }
    }
    "ready" | "update" -> {
      use saved <- decode.optional_field("saved_text", "", decode.string)
      use target <- decode.optional_field("saved_target", "", decode.string)
      let restore = !m.initialized && m.draft == "" && m.reply_to == ""
      use can_invite <- decode.optional_field("can_invite", False, decode.bool)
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
      use more <- decode.optional_field("more", False, decode.bool)
      use limit <- decode.optional_field("limit", 50, decode.int)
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
      let rooms =
        list.sort(rooms, fn(a, b) {
          case
            a.status == "request" || a.status == "invited",
            b.status == "request" || b.status == "invited"
          {
            True, False -> int.compare(0, 1)
            False, True -> int.compare(1, 0)
            _, _ -> int.compare(b.at, a.at)
          }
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
      let unread = case !m.initialized || !string.starts_with(m.room, "game-") {
        True -> 0
        False ->
          list.fold(posts, m.unread, fn(n, p) {
            case p.mine || list.any(m.posts, fn(old) { old.seq == p.seq }) {
              True -> n
              False -> n + 1
            }
          })
      }
      let typers = case rooms {
        [r] if r.status == "open" ->
          list.filter(m.typers, fn(who) {
            { r.actors == [] || list.contains(r.actors, who.0) }
            && !list.any(posts, fn(p) {
              !p.mine
              && p.details.actor == who.0
              && !list.any(m.posts, fn(old) { p.seq == old.seq })
            })
          })
        _ -> []
      }
      decode.success(
        Model(
          ..m,
          status: Online,
          error: case m.status {
            Offline | Loading | Denied -> ""
            Online -> m.error
          },
          initialized: True,
          draft: case restore {
            True -> saved
            False -> m.draft
          },
          reply_to: case restore {
            True -> target
            False -> m.reply_to
          },
          presence: case rooms {
            [room, ..] if room.status == "open" ->
              case m.rooms {
                [old] if old.actors == room.actors -> m.presence
                _ -> ""
              }
            _ -> ""
          },
          unread:,
          rooms:,
          posts: list.take(messages, limit),
          more:,
          first: case m.initialized, rooms {
            False, [room, ..] -> room.first
            _, _ -> m.first
          },
          outbox: list.filter(m.outbox, fn(o) {
            !list.any(posts, fn(p) { p.mine && p.id == o.id })
          }),
          can_request:,
          can_invite:,
          can_send:,
          can_close:,
          typers:,
        ),
      )
    }
    "viewport" -> {
      use away <- decode.field("away", decode.bool)
      decode.success(Model(..m, away:))
    }
    "remove" -> {
      use id <- decode.field("id", decode.string)
      decode.success(
        Model(..m, rooms: list.filter(m.rooms, fn(r) { r.id != id })),
      )
    }
    "online" -> decode.success(Model(..m, presence: "Online"))
    "away" -> decode.success(Model(..m, presence: "Away"))
    "absent" -> {
      use time <- decode.optional_field("time", "", decode.string)
      decode.success(
        Model(..m, presence: case time {
          "" -> "Offline"
          _ -> "Last seen " <> time
        }),
      )
    }
    "typing" | "idle" -> {
      use actor <- decode.optional_field("actor", "", decode.string)
      use name <- decode.optional_field("name", "", decode.string)
      let other = list.filter(m.typers, fn(who) { who.0 != actor })
      decode.success(
        Model(..m, typers: case kind {
          "typing" -> [#(actor, name), ..other]
          _ -> other
        }),
      )
    }
    "offline" -> {
      use reason <- decode.optional_field("reason", "", decode.string)
      decode.success(
        Model(
          ..m,
          status: Offline,
          error: case reason {
            "joining" -> "Couldn’t join the chat. Retrying…"
            _ -> ""
          },
          presence: "",
          pending: "",
          typers: [],
          outbox: save_draft(m).outbox,
        ),
      )
    }
    "denied" -> {
      use reason <- decode.optional_field("reason", "", decode.string)
      let error = case reason {
        "invalid_link" ->
          "This chat request has ended or the invitation has expired."
        "join_denied" ->
          "Couldn’t join this chat. The room may be full or this account may not have access."
        _ -> ""
      }
      decode.success(Model(..init(m.room), status: Denied, error:))
    }
    "error" -> {
      use error <- decode.field("error", decode.string)
      use id <- decode.optional_field("id", "", decode.string)
      let pending = case id == m.pending || id == "" {
        True -> ""
        False -> m.pending
      }
      use target <- decode.optional_field("target", "", decode.string)
      let outbox =
        list.map(m.outbox, fn(o) {
          case o.id == id {
            True if target != "" && target == o.target ->
              Outgoing(..o, delivery: MissingOriginal, target: "")
            True -> Outgoing(..o, delivery: Unconfirmed)
            False -> o
          }
        })
      case
        list.find(outbox, fn(o) { o.id == id && o.delivery == MissingOriginal })
      {
        Ok(o) if m.draft == "" && m.reply_to == "" ->
          decode.success(
            Model(
              ..m,
              error:,
              pending:,
              draft: o.text,
              outbox: list.filter(outbox, fn(item) { item.id != id }),
            ),
          )
        _ -> decode.success(Model(..m, error:, pending:, outbox:))
      }
    }
    "history" -> {
      use id <- decode.field("id", decode.string)
      use target <- decode.field("target", decode.string)
      use revision <- decode.field("revision", decode.string)
      use versions <- decode.field("versions", decode.list(version_decoder()))
      use next <- decode.optional_field("next", "", decode.string)
      let previous = case
        m.history.seq == target && m.history.revision == revision
      {
        True -> m.history.versions
        False -> []
      }
      case m.pending == id && id != "" {
        True ->
          decode.success(
            Model(
              ..m,
              pending: "",
              history: History(
                target,
                revision,
                list.append(previous, versions),
                next,
              ),
            ),
          )
        False -> decode.success(m)
      }
    }
    "ack" -> {
      use id <- decode.field("id", decode.string)
      case id == m.pending {
        True ->
          decode.success(
            Model(
              ..reset_picker(m),
              pending: "",
              confirming: False,
              error: "",
              selected: "",
              editor: "",
              editing: False,
              deleting: False,
              blocking: False,
            ),
          )
        False ->
          decode.success(
            Model(..m, outbox: list.filter(m.outbox, fn(o) { o.id != id })),
          )
      }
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
        False -> reconcile(next)
      }
    Error(_) ->
      Model(
        ..m,
        error: "Couldn’t load a chat update. Refresh the page to try again.",
      )
  }
}

/// The game panel is the sole source of truth for whether the chat is visible.
pub fn mark_read(m: Model) -> Model {
  Model(..m, unread: 0)
}

/// Stop accepting more messages until an earlier send succeeds or is discarded.
pub fn outbox_full(m: Model) -> Bool {
  list.length(m.outbox) >= 20
}

/// Allow Enter and the shared submit button under identical conditions.
pub fn can_submit(m: Model) -> Bool {
  let text = string.trim(m.draft)
  let allowed = case m.room {
    "" -> m.can_request && string.byte_size(text) <= 120
    _ ->
      m.can_send
      && m.attachment == Empty
      && !m.editing
      && string.byte_size(text) <= 4096
      && !outbox_full(m)
  }
  allowed
  && m.status == Online
  && m.pending == ""
  && { m.room == "" || text != "" }
}

fn send(kind: String, text: String, id: String) -> Effect(Msg) {
  effect.from(fn(_) { command(kind, text, id, "") })
}

fn composer_focus(room: String, latest: Bool) -> Effect(Msg) {
  effect.from(fn(_) { focus_composer(room, latest) })
}

const file_limit = 524_288

const file_too_large = "This file is too large. Choose a file up to 512 KiB."

fn upload_failure(status: Int) -> FileState {
  case status {
    400 | 415 ->
      Rejected("Choose a JPEG, PNG, PDF or plain text file with a short name.")
    401 | 403 | 404 ->
      Rejected(
        "You can’t send files in this chat. Cancel to return to your draft.",
      )
    413 -> Rejected(file_too_large)
    409 ->
      UploadFailed("Couldn’t post the file. Check the chat before retrying.")
    429 -> UploadFailed("Too many uploads. Wait 30 seconds and try again.")
    0 ->
      UploadFailed(
        "Couldn’t confirm the upload. Check your connection and try again.",
      )
    _ -> UploadFailed("Couldn’t send the file. Try again.")
  }
}

// Keep file work separate from the text draft. Every callback is scoped to
// this selection, including when someone cancels and picks another image.
fn pick(
  m: Model,
  file: Dynamic,
  name: String,
  size: Int,
) -> #(Model, Effect(Msg)) {
  let ext = string.lowercase(name) |> string.split(".") |> list.last
  let state = case size, ext {
    0, _ -> Rejected("This file is empty. Choose another file.")
    _, Ok("png") | _, Ok("jpg") | _, Ok("jpeg") -> Inspecting
    n, _ if n > file_limit -> Rejected(file_too_large)
    _, Ok("txt") | _, Ok("pdf") -> FileReady
    _, _ -> Rejected("Choose a JPEG, PNG, PDF or text file.")
  }
  let id = message_id()
  let selection = Selection(file, name, size, 0, id, "", state)
  let check = case state {
    Inspecting ->
      effect.from(fn(dispatch) {
        use prepared, bytes, preview, resized, error <- prepare_image(
          file,
          file_limit,
          4096,
        )
        let state = case error {
          "" -> FileReady
          _ -> Rejected(error)
        }
        let resized_from = case resized {
          True -> size
          False -> 0
        }
        dispatch(
          Inspected(Selection(
            prepared,
            name,
            bytes,
            resized_from,
            id,
            preview,
            state,
          )),
        )
      })
    _ -> effect.none()
  }
  #(
    Model(
      ..m,
      attachment: Chosen(selection),
      selected: "",
      deleting: False,
      copied: False,
      error: "",
      options: False,
      search: "",
    ),
    effect.batch([check, composer_focus(m.room, False)]),
  )
}

/// Only save a changed message that still belongs to the current sender.
pub fn can_save_edit(m: Model) -> Bool {
  let text = string.trim(m.editor)
  m.editing
  && m.can_send
  && m.status == Online
  && m.pending == ""
  && text != ""
  && string.byte_size(text) <= 4096
  && list.any(m.posts, fn(p) {
    p.seq == m.selected
    && p.mine
    && !p.details.deleted
    && !p.details.file
    && p.role == ""
    && p.text != text
  })
}

fn change(
  m: Model,
  kind: String,
  target: String,
  text: String,
) -> #(Model, Effect(Msg)) {
  case m.pending == "" && m.status == Online {
    False -> #(m, effect.none())
    True -> {
      let id = message_id()
      #(
        Model(..m, pending: id, error: ""),
        effect.from(fn(_) { command(kind, text, id, target) }),
      )
    }
  }
}

/// Restrict the existing account picker to remaining places in the room.
pub fn slots(m: Model) -> Int {
  case m.room, m.rooms {
    "", _ -> 7
    _, [room] -> room.invite_slots
    _, _ -> 0
  }
}

// A shared link may arrive before the first authorized frame or while a
// previous request is in flight. Resolve it once, never on every live update.
fn locate_message(m: Model) -> #(Model, Effect(Msg)) {
  let seq = m.locate
  let next = Model(..m, locate: "")
  case list.find(m.posts, fn(post) { post.seq == seq }) {
    Ok(post) if !post.details.deleted -> #(
      next,
      effect.from(fn(_) { jump(seq) }),
    )
    Error(_) if m.more -> change(next, "older", seq, "")
    _ -> #(
      Model(
        ..next,
        error: "The original message is unavailable. It may have expired or been removed.",
      ),
      effect.none(),
    )
  }
}

/// Keep each draft separate until its corresponding operation succeeds.
pub fn update(m: Model, msg: Msg) -> #(Model, Effect(Msg)) {
  let #(next, fx) = update_message(m, msg)
  let #(next, fx) = case
    next.locate != "" && next.pending == "" && next.status == Online
  {
    True -> {
      let #(next, jump) = locate_message(next)
      #(next, effect.batch([fx, jump]))
    }
    False -> #(next, fx)
  }
  let save =
    m.room != ""
    && !string.starts_with(m.room, "game-")
    && next.status != Denied
    && { next.draft != m.draft || next.reply_to != m.reply_to }
  case save {
    True -> #(
      next,
      effect.batch([
        fx,
        effect.from(fn(_) {
          persist_draft(next.room, next.draft, next.reply_to)
        }),
      ]),
    )
    False -> #(next, fx)
  }
}

fn update_message(m: Model, msg: Msg) -> #(Model, Effect(Msg)) {
  case msg {
    NotifyAgain -> change(m, "retry-notification", m.room, "")
    NewChat -> {
      let id = message_id()
      #(
        Model(
          ..reset_picker(m),
          picker: id,
          pending: id,
          error: "",
          options: False,
          search: "",
        ),
        send(
          case m.room {
            "" -> "members"
            _ -> "room-members"
          },
          m.room,
          id,
        ),
      )
    }
    CancelNew -> #(
      Model(..reset_picker(m), pending: "", error: ""),
      effect.none(),
    )
    FilterMembers(filter) -> #(Model(..m, filter:), effect.none())
    ChooseMember(key, checked) -> {
      let rest = list.filter(m.selected_members, fn(x) { x != key })
      let selected_members = case
        checked
        && list.length(rest) < slots(m)
        && list.any(option.unwrap(m.members, []), fn(member) {
          member.key == key
        })
      {
        True -> [key, ..rest]
        False -> rest
      }
      #(Model(..m, selected_members:), effect.none())
    }
    Invite ->
      case
        { m.can_invite || m.room != "" }
        && list.length(m.selected_members) <= slots(m)
        && m.selected_members != []
        && m.pending == ""
        && m.picker != ""
      {
        True -> #(
          Model(..m, pending: m.picker, error: ""),
          send(
            case m.room {
              "" -> "threads"
              _ -> "invite"
            },
            json.to_string(json.array(m.selected_members, json.string)),
            m.picker,
          ),
        )
        False -> #(m, effect.none())
      }
    Answer(room, accept) ->
      case
        m.pending == ""
        && list.any(m.rooms, fn(r) { r.id == room && r.status == "invited" })
      {
        True -> #(
          Model(..m, pending: room, error: ""),
          send(
            case accept {
              True -> "accept-invite"
              False -> "decline-invite"
            },
            room,
            room,
          ),
        )
        False -> #(m, effect.none())
      }
    Leave -> #(
      Model(..m, pending: "leave"),
      effect.from(fn(dispatch) {
        leave_chat(m.room, fn(ok) { dispatch(Left(m.room, ok)) })
      }),
    )
    Left(_, _) -> #(
      Model(..m, pending: "", error: "Could not leave this chat. Try again."),
      effect.none(),
    )
    Frame("earlier") ->
      case
        m.more && m.search == "" && !m.editing && m.picker == "" && !m.options
      {
        True -> change(m, "older", "", "")
        False -> #(m, effect.none())
      }
    Frame(raw) -> {
      let next = receive(m, raw)
      case m.editing && !next.editing && next.can_send {
        True -> #(next, composer_focus(m.room, False))
        False -> #(next, effect.none())
      }
    }
    Emoji(emoji) -> #(
      Model(..m, draft: m.draft <> emoji, options: False, search: ""),
      effect.from(fn(_) { jump("") }),
    )
    Pick(file, name, size) ->
      case m.can_send, m.attachment, m.editing {
        True, Empty, False -> pick(m, file, name, size)
        _, _, _ -> #(m, effect.none())
      }
    Inspected(prepared) ->
      case m.attachment {
        Chosen(s) if s.id == prepared.id && s.state == Inspecting -> #(
          Model(..m, attachment: Chosen(prepared)),
          effect.none(),
        )
        _ -> #(m, effect.none())
      }
    CancelFile ->
      case m.attachment {
        Chosen(s) if s.state != Uploading -> #(
          Model(..m, attachment: Empty),
          composer_focus(m.room, False),
        )
        _ -> #(m, effect.none())
      }
    Upload ->
      case m.attachment, m.can_send, m.status {
        Chosen(s), True, Online ->
          case s.state {
            FileReady | UploadFailed(_) -> #(
              Model(
                ..m,
                attachment: Chosen(Selection(..s, state: Uploading)),
                error: "",
              ),
              effect.from(fn(dispatch) {
                upload(m.room, s.id, s.file, fn(status) {
                  dispatch(Uploaded(s.id, status))
                })
              }),
            )
            _ -> #(m, effect.none())
          }
        _, _, _ -> #(m, effect.none())
      }
    Uploaded(id, status) ->
      case m.attachment {
        Chosen(s) if s.id == id && s.state == Uploading ->
          case status {
            204 -> #(
              Model(..m, attachment: Empty, options: False, search: ""),
              composer_focus(m.room, True),
            )
            _ -> #(
              Model(
                ..m,
                attachment: Chosen(
                  Selection(..s, state: upload_failure(status)),
                ),
              ),
              composer_focus(m.room, False),
            )
          }
        _ -> #(m, effect.none())
      }
    Options if m.editing -> #(m, effect.none())
    Options -> #(
      Model(
        ..m,
        options: !m.options,
        selected: "",
        deleting: False,
        copied: False,
        search: "",
        blocking: False,
        confirming: False,
      ),
      effect.none(),
    )
    ShowArchived -> #(Model(..m, archived: !m.archived), effect.none())
    Search(text) -> #(Model(..m, search: text), effect.none())
    Select(seq) ->
      case m.editing || m.pending != "" {
        True -> #(m, effect.none())
        False -> {
          let selected = case m.selected == seq {
            True -> ""
            False -> seq
          }
          let fx =
            effect.from(fn(_) { focus_actions(m.room, seq, selected != "") })
          #(
            Model(
              ..m,
              selected:,
              deleting: False,
              copied: False,
              history: no_history,
            ),
            fx,
          )
        }
      }
    Change(kind, target, text) ->
      case m.editing {
        True -> #(m, effect.none())
        False -> change(m, kind, target, text)
      }
    ReplyTo(seq) -> #(
      Model(..m, reply_to: seq, selected: "", options: False, search: ""),
      composer_focus(m.room, False),
    )
    RestoreRoom -> #(
      Model(..m, search: "", options: False, locate: ""),
      effect.from(fn(_) { jump("room") }),
    )
    Latest -> #(
      Model(..m, search: "", options: False, away: False, locate: ""),
      effect.from(fn(_) { jump("latest") }),
    )
    Original(seq) -> #(
      Model(..m, search: "", options: False, locate: seq, error: ""),
      effect.none(),
    )
    HideHistory -> #(Model(..m, history: no_history), effect.none())
    Edit(post) ->
      case
        m.attachment == Empty
        && m.pending == ""
        && m.selected == post.seq
        && m.can_send
        && post.mine
        && !post.details.deleted
        && !post.details.file
        && post.role == ""
      {
        True -> #(
          Model(
            ..m,
            editor: post.text,
            editing: True,
            options: False,
            search: "",
            deleting: False,
            error: "",
          ),
          composer_focus(m.room, False),
        )
        False -> #(m, effect.none())
      }
    EditText(text) ->
      case m.editing && m.pending == "" {
        True -> #(Model(..m, editor: text, error: ""), effect.none())
        False -> #(m, effect.none())
      }
    SaveEdit ->
      case can_save_edit(m) {
        True -> change(m, "edit", m.selected, string.trim(m.editor))
        False -> #(m, effect.none())
      }
    CancelEdit ->
      case m.editing && m.pending == "" {
        True -> #(
          Model(..m, editing: False, editor: "", selected: "", error: ""),
          composer_focus(m.room, False),
        )
        False -> #(m, effect.none())
      }
    Delete -> #(
      Model(..m, deleting: !m.deleting),
      effect.from(fn(_) { focus_actions(m.room, m.selected, True) }),
    )
    Block -> #(Model(..m, blocking: !m.blocking), effect.none())
    Copy(p) -> #(
      m,
      effect.from(fn(dispatch) {
        copy(p.text, fn(ok) { dispatch(Copied(p.seq, ok)) })
      }),
    )
    Copied(seq, ok) ->
      case m.selected == seq {
        True -> #(
          Model(..m, copied: ok, error: case ok {
            True -> ""
            False ->
              "Couldn’t copy the message. Select the text and copy it manually."
          }),
          effect.none(),
        )
        False -> #(m, effect.none())
      }
    Changed(_) if m.editing -> #(m, effect.none())
    Changed(text) -> {
      let pulse = case
        m.can_send
        && m.status == Online
        && string.trim(text) != ""
        && !string.starts_with(m.room, "game-")
      {
        True -> send("typing", "", "")
        False -> effect.none()
      }
      #(
        Model(
          ..m,
          draft: text,
          error: "",
          selected: "",
          deleting: False,
          copied: False,
        ),
        pulse,
      )
    }
    Submit ->
      case can_submit(m) {
        False -> #(m, effect.none())
        True -> {
          let id = message_id()
          let text = string.trim(m.draft)
          case m.room {
            "" -> #(
              Model(..m, pending: id, error: ""),
              send("request", text, id),
            )
            _ -> #(
              Model(
                ..m,
                draft: "",
                error: "",
                search: "",
                options: False,
                selected: "",
                deleting: False,
                copied: False,
                reply_to: "",
                outbox: [Outgoing(id, text, Sending, m.reply_to), ..m.outbox],
              ),
              effect.batch([
                effect.from(fn(_) { command("send", text, id, m.reply_to) }),
                composer_focus(m.room, True),
              ]),
            )
          }
        }
      }
    Retry(id) ->
      case
        list.find(m.outbox, fn(o) { o.id == id && o.delivery != Sending }),
        m.status,
        m.can_send
      {
        Ok(o), Online, True -> {
          let outbox =
            list.map(m.outbox, fn(item) {
              case item.id == id {
                True -> Outgoing(..item, delivery: Sending)
                False -> item
              }
            })
          #(
            Model(..m, outbox:, error: ""),
            effect.from(fn(_) { command("send", o.text, id, o.target) }),
          )
        }
        _, _, _ -> #(m, effect.none())
      }
    Discard(id) -> #(
      Model(
        ..m,
        outbox: list.filter(m.outbox, fn(o) {
          o.id != id || o.delivery == Sending
        }),
        error: "",
      ),
      effect.none(),
    )
    ConfirmClose -> #(
      Model(..m, confirming: True, options: False, blocking: False, search: ""),
      effect.none(),
    )
    CancelClose -> #(Model(..m, confirming: False), effect.none())
    Close | Respond ->
      case m.pending == "" && m.status == Online {
        True -> {
          let kind = case msg {
            Close -> "close"
            _ -> "respond"
          }
          let id = message_id()
          #(Model(..m, pending: id, error: ""), send(kind, "", id))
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
