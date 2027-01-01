import chat
import gleam/dynamic
import gleam/list
import gleam/option.{None, Some}
import gleam/string
import gleeunit/should
import lustre/element
import view/page/chat_index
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

pub fn link_errors_are_private_and_recoverable_test() {
  let m = chat.init("a") |> chat.receive(ready) |> chat.receive(reply)
  let expired =
    chat.receive(m, "{\"kind\":\"denied\",\"reason\":\"invalid_link\"}")
  expired.status |> should.equal(chat.Denied)
  expired.rooms |> should.equal([])
  expired.posts |> should.equal([])
  expired.error
  |> should.equal("This chat request has ended or the invitation has expired.")
  let restricted =
    chat.receive(m, "{\"kind\":\"denied\",\"reason\":\"join_denied\"}")
  string.contains(restricted.error, "account") |> should.be_true
  let retrying =
    chat.receive(m, "{\"kind\":\"offline\",\"reason\":\"joining\"}")
  string.contains(retrying.error, "Retrying") |> should.be_true
  chat.receive(retrying, ready).error |> should.equal("")
  chat.receive(expired, ready).error |> should.equal("")
}

pub fn request_failures_stay_with_the_pending_action_test() {
  let m =
    chat.Model(
      ..chat.init(""),
      status: chat.Online,
      pending: "active",
      draft: "Lee",
    )
  let error =
    "{\"kind\":\"request_error\",\"action\":\"request\",\"status\":503,\"id\":\"active\"}"
  let failed = chat.receive(m, error)
  failed.draft |> should.equal("Lee")
  failed.pending |> should.equal("")
  string.contains(failed.error, "Check All chats") |> should.be_true
  let next = chat.Model(..m, pending: "new")
  chat.receive(next, error) |> should.equal(next)
  let invite =
    chat.receive(
      m,
      "{\"kind\":\"request_error\",\"action\":\"accept-invite\",\"status\":409,\"id\":\"active\"}",
    )
  string.contains(invite.error, "invitation is no longer available")
  |> should.be_true
  let retry =
    chat.receive(
      m,
      "{\"kind\":\"request_error\",\"action\":\"retry-notification\",\"status\":409,\"id\":\"active\"}",
    )
  string.contains(retry.error, "notifying") |> should.be_true
}

pub fn retry_and_privacy_test() {
  let m = chat.init("a") |> chat.receive(ready)
  let #(m, _) = chat.update(m, chat.Changed("Hello"))
  let #(m, _) = chat.update(m, chat.Submit)
  m.draft |> should.equal("")
  let assert [sent] = m.outbox
  let m = chat.receive(m, "{\"kind\":\"offline\"}")
  let assert [failed] = m.outbox
  failed.delivery |> should.equal(chat.Unconfirmed)
  let m = chat.receive(m, ready)
  let #(m, _) = chat.update(m, chat.Retry(sent.id))
  let assert [retried] = m.outbox
  retried |> should.equal(sent)
  let #(m, _) = chat.update(m, chat.Changed("Next"))
  let m = chat.receive(m, "{\"kind\":\"ack\",\"id\":\"unrelated\"}")
  m.outbox |> should.equal([sent])
  let m = chat.receive(m, "{\"kind\":\"ack\",\"id\":\"" <> sent.id <> "\"}")
  m.outbox |> should.equal([])
  m.draft |> should.equal("Next")
  let m = m |> chat.receive(reply) |> chat.receive("{\"kind\":\"denied\"}")
  m.posts |> should.equal([])
  m.rooms |> should.equal([])
  m.draft |> should.equal("")
  m.status |> should.equal(chat.Denied)
}

pub fn unavailable_original_keeps_a_newer_draft_and_offers_a_new_message_test() {
  let m = chat.init("a") |> chat.receive(ready) |> chat.receive(reply)
  let #(m, _) = chat.update(m, chat.ReplyTo("105"))
  let #(m, _) = chat.update(m, chat.Changed("First reply"))
  let #(m, _) = chat.update(m, chat.Submit)
  let assert [sent] = m.outbox
  let #(m, _) = chat.update(m, chat.Changed("Next draft"))
  let m =
    chat.receive(
      m,
      "{\"kind\":\"error\",\"id\":\""
        <> sent.id
        <> "\",\"target\":\"105\",\"error\":\"The original message is unavailable.\"}",
    )
  let m = m |> chat.receive("{\"kind\":\"offline\"}") |> chat.receive(ready)
  let page = chat_room.view(m) |> element.fragment |> element.to_string
  string.contains(page, "Send as new") |> should.be_true
  let #(m, _) = chat.update(m, chat.Retry(sent.id))
  let assert [retried] = m.outbox
  retried.id |> should.equal(sent.id)
  retried.text |> should.equal("First reply")
  retried.target |> should.equal("")
  m.draft |> should.equal("Next draft")
}

pub fn reconnect_preserves_the_people_reload_action_test() {
  let online = "{\"kind\":\"ready\",\"can_request\":true,\"can_invite\":true}"
  let m = chat.Model(..chat.init(""), picker: "a", pending: "a")
  let m =
    m
    |> chat.receive(online)
    |> chat.receive(
      "{\"kind\":\"request_error\",\"action\":\"members\",\"id\":\"a\",\"status\":503}",
    )
    |> chat.receive("{\"kind\":\"offline\"}")
    |> chat.receive(online)
  let page = chat_index.picker(m) |> element.to_string
  string.contains(page, "Reload people") |> should.be_true
  string.contains(page, "No public accounts") |> should.be_false
  let #(retry, _) = chat.update(m, chat.NewChat)
  let loaded =
    chat.receive(
      retry,
      "{\"kind\":\"members\",\"id\":\"" <> retry.picker <> "\",\"members\":[]}",
    )
  let page = chat_index.picker(loaded) |> element.to_string
  string.contains(page, "No public accounts") |> should.be_true
  string.contains(page, "Reload people") |> should.be_false
}

pub fn history_and_typing_test() {
  let m = chat.init("a") |> chat.receive(ready)
  let m = chat.receive(m, "{\"kind\":\"typing\"}")
  m.typers |> list.is_empty |> should.be_false
  let m = m |> chat.receive(reply) |> chat.receive(reply)
  m.typers |> list.is_empty |> should.be_true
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

pub fn disabled_chat_and_two_typers_test() {
  let m = chat.init("a") |> chat.receive(ready)
  let m =
    m
    |> chat.receive("{\"kind\":\"typing\",\"actor\":\"A\",\"name\":\"Alex\"}")
    |> chat.receive("{\"kind\":\"typing\",\"actor\":\"B\",\"name\":\"Alex\"}")
  m.typers |> list.length |> should.equal(2)
  let m = chat.receive(m, "{\"kind\":\"idle\",\"actor\":\"B\"}")
  m.typers |> should.equal([#("A", "Alex")])
  let m =
    chat.receive(
      m,
      "{\"kind\":\"update\",\"rooms\":[{\"id\":\"a\",\"status\":\"inactive\",\"name\":\"Alex\",\"invite_slots\":7}]}",
    )
  m.typers |> should.equal([])
  chat.slots(m) |> should.equal(7)
  chat.can_submit(chat.Model(..m, draft: "test")) |> should.be_false
}

pub fn saved_reply_is_scoped_and_deleted_source_detaches_test() {
  let m =
    chat.init("a")
    |> chat.receive(
      "{\"kind\":\"ready\",\"rooms\":[{\"id\":\"a\",\"status\":\"open\",\"name\":\"Guest\"}],\"saved_text\":\"Draft\",\"saved_target\":\"42\",\"can_send\":true}",
    )
  chat.save_draft(m).target |> should.equal("42")
  let #(m, _) = chat.update(m, chat.Changed("Updated"))
  let m = chat.receive(m, ready)
  m.draft |> should.equal("Updated")
  let m =
    chat.receive(
      m,
      "{\"kind\":\"update\",\"messages\":[{\"seq\":\"42\",\"text\":\"\",\"at\":1,\"mine\":false,\"deleted\":true}]}",
    )
  m.reply_to |> should.equal("")
  m.draft |> should.equal("Updated")
  chat.receive(m, "{\"kind\":\"denied\"}").draft |> should.equal("")
}

pub fn expired_reply_preview_is_redacted_test() {
  let m =
    chat.init("a")
    |> chat.receive(ready)
    |> chat.receive(
      "{\"kind\":\"update\",\"messages\":[{\"seq\":\"45\",\"text\":\"Answer\",\"at\":12,\"mine\":false,\"reply_to\":\"42\",\"reply_text\":\"Original\",\"reply_at\":3}]}",
    )
  let m = chat.receive(m, "{\"kind\":\"ping\",\"cutoff\":3}")
  let assert [post] = m.posts
  post.details.reply.text |> should.equal("")
  post.details.reply.seq |> should.equal("42")
}

pub fn claimed_request_disappears_test() {
  let list = chat.init("") |> chat.receive(ready)
  let list = chat.receive(list, "{\"kind\":\"remove\",\"id\":\"a\"}")
  list.rooms |> should.equal([])
}

pub fn moderation_replaces_room_messages_test() {
  let m = chat.init("a") |> chat.receive(ready) |> chat.receive(reply)
  let #(m, _) = chat.update(m, chat.Options)
  let #(m, _) = chat.update(m, chat.Select("105"))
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
  string.contains(html, "Report message") |> should.be_true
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
  string.contains(thread, "Message actions") |> should.be_true
}

pub fn inbox_activity_test() {
  let frame =
    "{\"kind\":\"ready\",\"rooms\":[{\"id\":\"a\",\"status\":\"open\",\"name\":\"Guest\",\"preview\":\"Hi\",\"at\":10,\"unread\":2},{\"id\":\"b\",\"status\":\"closed\",\"name\":\"Old\",\"at\":1}]}"
  let m = chat.init("") |> chat.receive(frame)
  chat.attention(m.rooms) |> should.equal(2)
  let assert [first, ..] = m.rooms
  first.preview |> should.equal("Hi")
  chat.receive(m, "{\"kind\":\"denied\"}").rooms |> should.equal([])
}

pub fn deleted_post_drops_editor_and_history_test() {
  let m = chat.init("a") |> chat.receive(ready) |> chat.receive(reply)
  let m =
    chat.Model(
      ..m,
      selected: "105",
      editor: "secret",
      editing: True,
      pending: "inspect",
    )
  let history =
    "{\"kind\":\"history\",\"target\":\"105\",\"revision\":\"\",\"id\":\"inspect\",\"versions\":[{\"text\":\"original\",\"at\":1}]}"
  let m = chat.receive(m, history)
  m.history.versions |> should.equal([chat.Version("original", 1)])
  let m =
    chat.receive(
      m,
      "{\"kind\":\"update\",\"reset\":true,\"messages\":[{\"seq\":\"105\",\"mine\":false,\"text\":\"\",\"at\":1,\"deleted\":true}]}",
    )
  m.editor |> should.equal("")
  m.selected |> should.equal("")
  m.history.versions |> should.equal([])
  chat.receive(chat.Model(..m, pending: "inspect"), history).history.versions
  |> should.equal([])
  let html = chat_room.thread(m) |> element.to_string
  string.contains(html, "Message deleted") |> should.be_true
  string.contains(html, "Message actions") |> should.be_false
}

pub fn draft_and_editor_survive_unrelated_updates_test() {
  let m = chat.init("a") |> chat.receive(ready)
  let m =
    chat.receive(
      m,
      "{\"kind\":\"update\",\"messages\":[{\"seq\":\"7\",\"mine\":true,\"text\":\"Original\",\"at\":1}],\"can_send\":true}",
    )
  let assert [post] = m.posts
  let #(m, _) = chat.update(m, chat.Changed("Separate draft"))
  let #(m, _) = chat.update(m, chat.Select(post.seq))
  let #(m, _) = chat.update(m, chat.Edit(post))
  chat.can_submit(m) |> should.be_false
  let #(m, _) = chat.update(m, chat.EditText("Original  "))
  chat.can_save_edit(m) |> should.be_false
  let #(m, _) = chat.update(m, chat.EditText("Revised"))
  let m = chat.receive(m, reply) |> chat.receive("{\"kind\":\"typing\"}")
  m.editor |> should.equal("Revised")
  chat.can_save_edit(m) |> should.be_true
  let #(saving, _) = chat.update(m, chat.SaveEdit)
  chat.can_save_edit(saving) |> should.be_false
  let m =
    chat.receive(
      saving,
      "{\"kind\":\"error\",\"id\":\""
        <> saving.pending
        <> "\",\"error\":\"Please retry\"}",
    )
  m.editor |> should.equal("Revised")
  m.draft |> should.equal("Separate draft")
  let #(m, _) = chat.update(m, chat.CancelEdit)
  chat.can_submit(m) |> should.be_true
  m.editor |> should.equal("")
  m.selected |> should.equal("")
}

pub fn attachment_callbacks_follow_the_active_selection_test() {
  let m = chat.init("a") |> chat.receive(ready)
  let #(m, _) = chat.update(m, chat.Changed("Keep typing"))
  let pick = chat.Pick(dynamic.from("file"), "image.png", 100)
  let #(m, _) = chat.update(m, pick)
  let assert chat.Chosen(first) = m.attachment
  chat.can_submit(m) |> should.be_false
  let #(m, _) = chat.update(m, chat.CancelFile)
  let #(m, _) = chat.update(m, pick)
  let stale = chat.Selection(..first, preview: "stale", state: chat.FileReady)
  let #(m, _) = chat.update(m, chat.Inspected(stale))
  let assert chat.Chosen(second) = m.attachment
  second.preview |> should.equal("")
  let ready_file =
    chat.Selection(..second, preview: "preview", state: chat.FileReady)
  let #(m, _) = chat.update(m, chat.Inspected(ready_file))
  let #(m, _) = chat.update(m, chat.Upload)
  let m = chat.receive(m, reply)
  let #(next, _) = chat.update(m, chat.CancelFile)
  next |> should.equal(m)
  let #(m, _) = chat.update(m, chat.Uploaded(second.id, 204))
  m.attachment |> should.equal(chat.Empty)
  m.draft |> should.equal("Keep typing")
  let #(m, _) =
    chat.update(m, chat.Pick(dynamic.from("file"), "big.pdf", 524_289))
  let assert chat.Chosen(chosen) = m.attachment
  let assert chat.Rejected(_) = chosen.state
  let #(denied, _) = chat.update(m, chat.Frame("{\"kind\":\"denied\"}"))
  denied.attachment |> should.equal(chat.Empty)
  denied.draft |> should.equal("")
}

pub fn rejected_upload_requires_a_new_selection_and_keeps_the_draft_test() {
  let m = chat.init("a") |> chat.receive(ready)
  let #(m, _) = chat.update(m, chat.Changed("Keep this"))
  let #(m, _) = chat.update(m, chat.Pick(dynamic.from("file"), "text.txt", 5))
  let assert chat.Chosen(file) = m.attachment
  let #(m, _) = chat.update(m, chat.Upload)
  let #(m, _) = chat.update(m, chat.Uploaded(file.id, 400))
  let assert chat.Chosen(chat.Selection(state: chat.Rejected(_), ..)) =
    m.attachment
  let #(next, _) = chat.update(m, chat.Upload)
  next |> should.equal(m)
  let #(m, _) = chat.update(m, chat.CancelFile)
  m.draft |> should.equal("Keep this")
}

pub fn resized_image_preview_and_retry_use_the_same_prepared_file_test() {
  let m = chat.init("a") |> chat.receive(ready)
  let #(m, _) = chat.update(m, chat.Changed("Before choosing a photo"))
  let #(m, _) =
    chat.update(m, chat.Pick(dynamic.from("original"), "photo.JPG", 2_097_152))
  let assert chat.Chosen(input) = m.attachment
  input.state |> should.equal(chat.Inspecting)
  let #(next, _) = chat.update(m, chat.Upload)
  next |> should.equal(m)
  let prepared =
    chat.Selection(
      ..input,
      file: dynamic.from("resized"),
      bytes: 409_600,
      resized_from: input.bytes,
      preview: "preview",
      state: chat.FileReady,
    )
  let #(m, _) = chat.update(m, chat.Inspected(prepared))
  let html = chat_room.thread(m) |> element.to_string
  string.contains(html, "Resized · 2.0 MiB → 400 KiB") |> should.be_true
  let #(m, _) = chat.update(m, chat.Upload)
  let #(m, _) = chat.update(m, chat.Uploaded(input.id, 0))
  let #(m, _) = chat.update(m, chat.Upload)
  m.attachment
  |> should.equal(chat.Chosen(chat.Selection(..prepared, state: chat.Uploading)))
  let #(m, _) = chat.update(m, chat.Uploaded(input.id, 204))
  m.attachment |> should.equal(chat.Empty)
  m.draft |> should.equal("Before choosing a photo")
}

pub fn contact_name_is_optional_but_messages_require_text_test() {
  let inbox =
    chat.init("") |> chat.receive("{\"kind\":\"ready\",\"can_request\":true}")
  chat.can_submit(inbox) |> should.be_true
  let #(pending, _) = chat.update(inbox, chat.Submit)
  chat.can_submit(pending) |> should.be_false
  pending.draft |> should.equal("")
  chat.init("a") |> chat.receive(ready) |> chat.can_submit |> should.be_false
}

pub fn private_selection_survives_live_invitations_and_resets_test() {
  let m =
    chat.init("")
    |> chat.receive(
      "{\"kind\":\"ready\",\"can_request\":true,\"can_invite\":true}",
    )
  let m =
    chat.Model(
      ..m,
      picker: "active",
      members: Some([chat.Member("Lee", "one"), chat.Member("Max", "two")]),
    )
  let #(m, _) = chat.update(m, chat.ChooseMember("one", True))
  let m =
    chat.receive(
      m,
      "{\"kind\":\"update\",\"can_request\":true,\"can_invite\":true,\"rooms\":[{\"id\":\"b\",\"name\":\"Pat\",\"status\":\"invited\"}]}",
    )
  let #(m, _) = chat.update(m, chat.ChooseMember("two", True))
  chat.attention(m.rooms) |> should.equal(1)
  m.selected_members |> should.equal(["two", "one"])
  let #(cancelled, _) = chat.update(m, chat.CancelNew)
  cancelled.members |> should.equal(None)
  chat.receive(
    cancelled,
    "{\"kind\":\"members\",\"id\":\"active\",\"members\":[{\"key\":\"one\",\"username\":\"Lee\"}]}",
  ).members
  |> should.equal(None)
  chat.receive(m, "{\"kind\":\"denied\"}").selected_members |> should.equal([])
}

pub fn room_activity_does_not_replace_messages_test() {
  let m =
    chat.init("a")
    |> chat.receive(
      "{\"kind\":\"ready\",\"can_send\":true,\"rooms\":[{\"id\":\"a\",\"status\":\"open\",\"name\":\"Guest\",\"participants\":[\"Guest\",\"Max\",\"Lee\"],\"activity\":[{\"name\":\"Max\",\"at\":1,\"action\":\"joined\"},{\"name\":\"Lee\",\"at\":3,\"action\":\"left\"}]}],\"messages\":[{\"seq\":\"7\",\"at\":2,\"mine\":false,\"text\":\"Hello\"}]}",
    )
  let page = chat_room.view(m) |> element.fragment |> element.to_string
  string.contains(page, "Max joined") |> should.be_true
  string.contains(page, "Lee left") |> should.be_true
  string.contains(page, "Hello") |> should.be_true
  list.length(m.posts) |> should.equal(1)
}
