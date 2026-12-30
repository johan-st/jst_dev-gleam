import chat
import gleam/list
import gleam/string
import gleeunit/should
import lustre/element
import view/page/chat_room

const ready = "{\"kind\":\"ready\",\"rooms\":[{\"id\":\"a\",\"status\":\"open\",\"name\":\"Guest\"}],\"can_send\":true,\"reset\":true}"

const reply = "{\"kind\":\"update\",\"rooms\":[{\"id\":\"a\",\"status\":\"open\",\"name\":\"Guest\"}],\"can_send\":true,\"messages\":[{\"seq\":\"105\",\"mine\":false,\"text\":\"Hello\",\"at\":1}]}"

pub fn room_ready_before_first_message_test() {
  let m = chat.init("a") |> chat.receive(ready)
  m.status |> should.equal(chat.Online)
  let html = chat_room.view(m) |> element.fragment |> element.to_string
  string.contains(html, "No messages yet") |> should.be_true
  string.contains(html, "Send") |> should.be_true
  m |> chat.can_submit |> should.be_false
}

pub fn retry_and_privacy_test() {
  let m = chat.init("a") |> chat.receive(ready)
  let #(m, _) = chat.update(m, chat.Changed("Hello"))
  let #(m, _) = chat.update(m, chat.Submit)
  m.draft |> should.equal("Hello")
  m |> chat.can_submit |> should.be_false
  let m = chat.receive(m, "{\"kind\":\"offline\"}")
  m.draft |> should.equal("Hello")
  let m = chat.receive(m, ready)
  m |> chat.can_submit |> should.be_true
  let #(m, _) = chat.update(m, chat.Submit)
  let #(m, _) = chat.update(m, chat.Changed("Next"))
  let m = chat.receive(m, "{\"kind\":\"ack\"}")
  m.draft |> should.equal("Next")
  let m = m |> chat.receive(reply) |> chat.receive("{\"kind\":\"denied\"}")
  m.posts |> should.equal([])
  m.rooms |> should.equal([])
  m.draft |> should.equal("")
  m.status |> should.equal(chat.Denied)
}

pub fn history_and_typing_test() {
  let m = chat.init("a") |> chat.receive(ready)
  let m = chat.receive(m, "{\"kind\":\"typing\"}")
  m.typing |> should.be_true
  let m = m |> chat.receive(reply) |> chat.receive(reply)
  m.typing |> should.be_false
  m.posts |> list.length |> should.equal(1)
  let html = chat_room.view(m) |> element.fragment |> element.to_string
  string.contains(html, "Hello") |> should.be_true
  let other =
    string.replace(reply, "\"a\"", "\"b\"") |> string.replace("105", "199")
  chat.receive(m, other) |> should.equal(m)
  chat.receive(m, "{\"kind\":\"ping\",\"cutoff\":1}").posts |> should.equal([])
  let fresh = chat.receive(m, ready)
  fresh.posts |> should.equal([])
}

pub fn claimed_request_disappears_test() {
  let list = chat.init("") |> chat.receive(ready)
  let list = chat.receive(list, "{\"kind\":\"remove\",\"id\":\"a\"}")
  list.rooms |> should.equal([])
}

pub fn moderation_replaces_room_messages_test() {
  let m = chat.init("a") |> chat.receive(ready) |> chat.receive(reply)
  let html = chat_room.view(m) |> element.fragment |> element.to_string
  string.contains(html, "Report room") |> should.be_true
  string.contains(html, "Report message") |> should.be_true
  let m =
    chat.receive(
      m,
      "{\"kind\":\"update\",\"reset\":true,\"rooms\":[{\"id\":\"a\",\"status\":\"open\",\"name\":\"Guest\"}]}",
    )
  m.posts |> should.equal([])
}

pub fn room_chat_badges_unread_reconnect_and_revocation_test() {
  let room = "game-ABCD2345"
  let history = string.replace(ready, "\"a\"", "\"" <> room <> "\"")
  let post =
    reply
    |> string.replace("\"a\"", "\"" <> room <> "\"")
    |> string.replace(
      "\"at\":1",
      "\"at\":1,\"role\":\"spectator\",\"name\":\"Guest TEST\"",
    )
  let initial = chat.init(room) |> chat.receive(history)
  let unread = initial |> chat.receive(post) |> chat.receive(post)
  unread.unread |> should.equal(1)
  let opened = chat.mark_read(unread)
  opened.unread |> should.equal(0)
  let empty = initial |> chat_room.game |> element.to_string
  string.contains(empty, "Players and spectators") |> should.be_true
  let html = opened |> chat_room.game |> element.to_string
  string.contains(html, "Players and spectators") |> should.be_false
  string.contains(html, "Spectator") |> should.be_true
  string.contains(html, "Guest TEST") |> should.be_true
  string.contains(html, "Report message") |> should.be_false
  let #(draft, _) = chat.update(opened, chat.Changed("next"))
  let reconnect =
    draft
    |> chat.receive("{\"kind\":\"offline\"}")
    |> chat.receive(string.replace(post, "update", "ready"))
  reconnect.draft |> should.equal("next")
  reconnect.unread |> should.equal(0)
  reconnect.posts |> should.equal(opened.posts)
  let denied = chat.receive(reconnect, "{\"kind\":\"denied\"}")
  denied.posts |> should.equal([])
  denied.draft |> should.equal("")
  denied.can_send |> should.be_false
}

pub fn compact_conversation_and_game_chat_use_the_same_controls_test() {
  let model = chat.init("a") |> chat.receive(ready) |> chat.receive(reply)
  let standalone =
    chat_room.view(model) |> element.fragment |> element.to_string
  let embedded = chat_room.game(model) |> element.to_string
  let thread = chat_room.thread(model) |> element.to_string
  string.contains(standalone, thread) |> should.be_true
  string.contains(embedded, thread) |> should.be_true
  string.contains(thread, "aria-label=\"Message\"") |> should.be_true
  string.contains(thread, "Report message") |> should.be_true
}
