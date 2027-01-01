import chat
import gleam/int
import gleam/list
import gleam/option.{None, Some}
import gleam/string
import lustre/attribute as attr
import lustre/element.{type Element}
import lustre/element/html
import routes
import view/page/chat_index
import view/ui

fn message(
  m: chat.Model,
  p: chat.Post,
  seen: String,
  latest: String,
  grouped: Bool,
) -> Element(chat.Msg) {
  let name = case p.mine, p.name {
    True, _ if p.role == "" || p.name == "" -> "You"
    True, name -> "You · " <> name
    False, "" -> "Reply"
    False, name -> name
  }
  case p.details.deleted {
    True ->
      ui.chat_message(
        name,
        p.mine,
        chat.clock(p.at),
        element.none(),
        ui.MessageDeleted,
        None,
      )
    False -> visible_message(m, p, name, seen, latest, grouped)
  }
}

fn edit_history(m: chat.Model, p: chat.Post) -> Element(chat.Msg) {
  case m.history.seq == p.seq {
    False -> element.none()
    True ->
      html.div(
        [
          attr.attribute("tabindex", "0"),
          attr.role("region"),
          attr.attribute("aria-label", "Edit history"),
          attr.class(
            "ml-2 max-h-[34dvh] overflow-y-auto overscroll-contain border-l-2 border-zinc-700 px-3 py-1 space-y-2 [overflow-wrap:anywhere]",
          ),
        ],
        [
          ui.help_text(
            "Current version · "
            <> chat.date(p.details.edited_at)
            <> " "
            <> chat.clock(p.details.edited_at),
          ),
          ..list.append(
            list.map(m.history.versions, fn(v) {
              html.div([], [
                ui.help_text(
                  "Previous version · "
                  <> chat.date(v.at)
                  <> " "
                  <> chat.clock(v.at),
                ),
                html.p(
                  [attr.class("text-sm text-zinc-300 whitespace-pre-wrap")],
                  [html.text(v.text)],
                ),
              ])
            }),
            case m.history.next {
              "" -> []
              cursor -> [
                ui.quiet_action(
                  "Older edits",
                  "Show older edits",
                  chat.Change("history", p.seq, cursor),
                ),
              ]
            },
          )
        ],
      )
  }
}

fn visible_message(
  m: chat.Model,
  p: chat.Post,
  name: String,
  seen: String,
  latest: String,
  grouped: Bool,
) -> Element(chat.Msg) {
  let badge = case p.role {
    "spectator" -> ui.status_badge("Spectator", ui.ColorOrange)
    "defenders" -> ui.status_badge("Defenders", ui.ColorTeal)
    "attackers" -> ui.status_badge("Attackers", ui.ColorPink)
    "" if p.mine && p.seq == latest ->
      case int.parse(seen), int.parse(p.seq) {
        Ok(last), Ok(seq) if last >= seq ->
          ui.status_badge("Read", ui.ColorTeal)
        _, _ -> ui.status_badge("Sent", ui.ColorNeutral)
      }
    _ -> element.none()
  }
  let actions =
    html.div([attr.class("flex min-h-8 items-center gap-2")], [
      case p.details.edited, m.history.seq == p.seq {
        True, True ->
          ui.quiet_action("Hide edits", "Hide edit history", chat.HideHistory)
        True, False if !m.editing ->
          ui.quiet_action(
            "Edited",
            "Show edit history",
            chat.Change("history", p.seq, ""),
          )
        _, _ -> element.none()
      },
      badge,
      case m.editing {
        True if m.selected == p.seq -> ui.status_badge("Editing", ui.ColorTeal)
        True -> element.none()
        False -> ui.message_menu(p.seq, m.selected == p.seq, chat.Select(p.seq))
      },
    ])
  let report = case p.mine || p.role == "" {
    True -> None
    False -> Some(chat.Report(p.seq))
  }
  let body = case p.details.file {
    True ->
      ui.MessageFile(
        p.text,
        "/api/chat/" <> m.room <> "/file/" <> p.seq,
        p.details.image,
      )
    False if grouped && !p.details.edited -> ui.MessageFollowup(p.text)
    False -> ui.MessageText(p.text)
  }
  html.div([], [
    case m.first == p.seq {
      True -> ui.status_badge("New messages", ui.ColorPink)
      False -> element.none()
    },
    case p.details.reply {
      chat.Reply(seq: "", ..) -> element.none()
      chat.Reply(deleted: True, ..) -> ui.help_text("↩ Message deleted")
      chat.Reply(text: "", ..) -> ui.help_text("↩ Message unavailable")
      ref -> ui.reply_link(ref.name, ref.text, chat.Original(ref.seq))
    },
    ui.chat_message(name, p.mine, chat.clock(p.at), actions, body, report),
    edit_history(m, p),
    case p.details.reactions {
      [] ->
        case p.details.reaction, p.details.other {
          "", "" -> element.none()
          mine, other -> ui.help_text(mine <> " " <> other)
        }
      reactions ->
        html.div(
          [
            attr.class(
              "flex flex-wrap gap-1 pl-2.5 pt-1 [overflow-wrap:anywhere]",
            ),
          ],
          list.map(reactions, fn(item) {
            html.span(
              [
                attr.class(
                  "inline-flex gap-1 items-center text-xs text-zinc-400",
                ),
              ],
              [
                ui.status_badge(item.emoji, case item.mine {
                  True -> ui.ColorTeal
                  False -> ui.ColorNeutral
                }),
                html.text(case item.mine {
                  True -> "You"
                  False -> item.name
                }),
              ],
            )
          }),
        )
    },
    case m.selected == p.seq && !m.editing {
      True -> actions_for(m, p)
      False -> element.none()
    },
  ])
}

fn actions_for(m: chat.Model, p: chat.Post) -> Element(chat.Msg) {
  let own = m.can_send && p.role == "" && p.mine
  let state = case m.pending, m.status {
    "", chat.Online -> ui.ButtonStateNormal
    _, _ -> ui.ButtonStateDisabled
  }
  let close = chat.Select(p.seq)
  let content = case own && m.deleting {
    True -> [
      html.p([attr.class("text-sm px-1 pt-1")], [
        html.text(case p.details.file {
          True -> "Remove this file from the chat for everyone?"
          False if p.details.edited ->
            "Delete this message and its edit history? Existing quotes will keep their original text."
          False ->
            "Delete this message for everyone in the chat? Existing quotes will keep their original text."
        }),
      ]),
      html.div([attr.class("grid grid-cols-2 gap-1")], [
        ui.compact_action(
          "Cancel",
          "Cancel message action",
          ui.ColorNeutral,
          ui.ButtonStateNormal,
          close,
        ),
        ui.compact_action(
          "Delete for everyone",
          "Confirm delete",
          ui.ColorRed,
          state,
          chat.Change("delete", p.seq, ""),
        ),
      ]),
    ]
    False -> [
      html.div([attr.class("grid grid-flow-col auto-cols-fr gap-1")], [
        ui.compact_action(
          case m.copied {
            True -> "Copied"
            False -> "Copy"
          },
          "Copy message",
          ui.ColorNeutral,
          ui.ButtonStateNormal,
          chat.Copy(p),
        ),
        case m.can_send && m.attachment == chat.Empty {
          True ->
            ui.compact_action(
              "Reply",
              "Reply to message",
              ui.ColorNeutral,
              ui.ButtonStateNormal,
              chat.ReplyTo(p.seq),
            )
          False -> element.none()
        },
        case own && !p.details.file && m.attachment == chat.Empty {
          True ->
            ui.compact_action(
              "Edit",
              "Edit message",
              ui.ColorTeal,
              state,
              chat.Edit(p),
            )
          False -> element.none()
        },
        case own, p.mine, p.role {
          True, _, _ ->
            ui.compact_action(
              "Delete",
              "Delete message",
              ui.ColorRed,
              state,
              chat.Delete,
            )
          _, False, "" ->
            ui.compact_action(
              "Report",
              "Report message",
              ui.ColorNeutral,
              state,
              chat.Report(p.seq),
            )
          _, _, _ -> element.none()
        },
      ]),
      case m.can_send && p.role == "" {
        True ->
          ui.emoji_bar(
            ["👍", "❤️", "😂", "🎉", "👀", "🙏"],
            Some(p.details.reaction),
            fn(emoji) {
              chat.Change("react", p.seq, case p.details.reaction == emoji {
                True -> ""
                False -> emoji
              })
            },
          )
        False -> element.none()
      },
    ]
  }
  ui.message_actions(p.seq, close, content)
}

fn tools(m: chat.Model, r: chat.Room) -> Element(chat.Msg) {
  let toggle = fn(
    active: Bool,
    yes: String,
    no: String,
    enable: String,
    disable: String,
  ) {
    let label = case active {
      True -> no
      False -> yes
    }
    ui.quiet_action(
      label,
      label,
      chat.Change(
        case active {
          True -> disable
          False -> enable
        },
        "",
        "",
      ),
    )
  }
  ui.conversation_options(chat.Options, [
    case r.participants {
      [] ->
        case r.peer {
          "" -> ui.help_text("Requested by " <> r.name)
          _ -> element.none()
        }
      names ->
        html.div([attr.class("min-w-0 [overflow-wrap:anywhere]")], [
          ui.help_text("Participants \u{b7} " <> string.join(names, ", ")),
        ])
    },
    case m.can_send && m.attachment == chat.Empty {
      True ->
        ui.emoji_bar(["🙂", "😂", "👍", "❤️", "🎉", "🙏", "👀", "👋"], None, chat.Emoji)
      False -> element.none()
    },
    ui.form_input(
      "Search loaded messages",
      m.search,
      "Find text",
      "search",
      False,
      None,
      chat.Search,
    ),
    html.div([attr.class("flex flex-wrap items-center gap-x-4")], [
      case r.invite_slots > 0 && m.pending == "" {
        True -> ui.quiet_action("Invite people", "Invite people", chat.NewChat)
        False -> element.none()
      },
      toggle(r.muted, "Mute", "Unmute", "mute", "unmute"),
      toggle(r.archived, "Archive", "Restore", "archive", "restore"),
      case m.can_close && !m.confirming {
        True -> ui.quiet_action("Close chat", "Close chat", chat.ConfirmClose)
        False -> element.none()
      },
      case r.status != "closed" && m.status == chat.Online && m.pending == "" {
        True -> ui.quiet_action("Report room", "Report room", chat.Report(""))
        False -> element.none()
      },
      case r.transfer {
        "available" ->
          ui.quiet_action(
            "Request transfer",
            "Request transfer",
            chat.Change("transfer", "", ""),
          )
        _ -> element.none()
      },
      case r.reopen {
        True ->
          ui.quiet_action(
            "Reopen",
            "Reopen chat",
            chat.Change("reopen", "", ""),
          )
        False -> element.none()
      },
      case r.can_leave && m.pending == "" {
        True -> ui.quiet_action("Leave chat", "Leave chat", chat.Leave)
        False -> element.none()
      },
      case r.blocked, m.can_close, r.can_block && r.peer != "" {
        True, _, _ ->
          ui.quiet_action(
            "Unblock",
            "Unblock chat",
            chat.Change("unblock", "", ""),
          )
        _, True, True -> ui.quiet_action("Block", "Block chat", chat.Block)
        _, _, _ -> element.none()
      },
    ]),
    case m.blocking {
      True ->
        ui.flex_between(
          ui.quiet_action("Cancel", "Cancel block", chat.Block),
          ui.quiet_action(
            "Block this person in private chats",
            "Confirm block",
            chat.Change("block", "", ""),
          ),
        )
      False -> element.none()
    },
    ui.help_text("Up to 500 messages · 7 days"),
    ui.help_text(
      "Shift+Enter for a new line · Files up to 512 KiB · Images resize on this device",
    ),
  ])
}

fn outgoing(o: chat.Outgoing, allow: Bool) -> #(String, Element(chat.Msg)) {
  let actions = case o.delivery {
    chat.Sending -> element.none()
    _ ->
      html.div([attr.class("flex gap-2")], [
        case allow {
          True if o.delivery == chat.MissingOriginal ->
            ui.quiet_action(
              "Send as new",
              "Send as new message",
              chat.Retry(o.id),
            )
          True -> ui.quiet_action("Retry", "Retry message", chat.Retry(o.id))
          False -> element.none()
        },
        ui.quiet_action("Discard", "Discard message", chat.Discard(o.id)),
      ])
  }
  let state = case o.delivery {
    chat.Unconfirmed -> "Not confirmed"
    chat.MissingOriginal -> "Original unavailable"
    chat.Sending -> "Sending…"
  }
  #(
    o.id,
    ui.chat_message("You", True, state, actions, ui.MessageText(o.text), None),
  )
}

// Keep membership changes in chronological order with the conversation.
// Grouping these labels with a row keeps read cursors tied to real messages.
fn membership_changes(events: List(chat.Activity)) -> Element(chat.Msg) {
  element.fragment(
    list.map(events, fn(a) {
      html.div(
        [
          attr.class(
            "py-1 text-center text-xs text-zinc-400 [overflow-wrap:anywhere]",
          ),
        ],
        [html.text(a.name <> " " <> a.action <> " \u{b7} " <> chat.clock(a.at))],
      )
    }),
  )
}

/// One compact log and composer, with the parent controlling the available height.
pub fn thread(m: chat.Model) -> Element(chat.Msg) {
  let seen = case m.rooms {
    [r, ..] -> r.seen
    _ -> ""
  }
  let posts = case string.trim(m.search) {
    "" -> m.posts
    query ->
      list.filter(m.posts, fn(p) {
        string.contains(string.lowercase(p.text), string.lowercase(query))
      })
  }
  let activity = case m.rooms, m.search {
    [room, ..], "" -> room.activity
    _, _ -> []
  }
  let latest = case list.find(posts, fn(p) { p.mine && !p.details.deleted }) {
    Ok(p) -> p.seq
    Error(_) -> ""
  }
  // Walk oldest to newest once, building the bottom-anchored list in reverse.
  let #(_, rows) =
    list.fold(list.reverse(posts), #(None, []), fn(acc, p: chat.Post) {
      let day = chat.date(p.at)
      let changes =
        list.filter(activity, fn(a) {
          a.at <= p.at
          && case acc.0 {
            Some(chat.Post(..) as prev) -> prev.at < a.at
            None -> !m.more
          }
        })
      let #(separator, grouped) = case acc.0 {
        Some(chat.Post(..) as prev) -> {
          let new_day = chat.date(prev.at) != day
          #(
            new_day,
            !new_day
              && changes == []
              && m.search == ""
              && p.seq != m.first
              && p.role == ""
              && p.details.reply.seq == ""
              && !prev.details.deleted
              && p.details.actor != ""
              && prev.details.actor == p.details.actor
              && prev.mine == p.mine
              && p.at - prev.at < 300_000,
          )
        }
        None -> #(True, False)
      }
      let row =
        html.div(
          [
            case !p.mine && !p.details.deleted {
              True -> attr.attribute("data-incoming", "")
              False -> attr.none()
            },
          ],
          [
            case separator {
              True ->
                html.div([attr.class("text-center py-1")], [ui.help_text(day)])
              False -> element.none()
            },
            membership_changes(changes),
            message(m, p, seen, latest, grouped),
          ],
        )
      #(Some(p), [#(p.seq, row), ..acc.1])
    })
  let recent = case posts {
    [p, ..] -> list.filter(activity, fn(a) { a.at > p.at })
    [] -> activity
  }
  let rows = case recent {
    [] -> rows
    _ -> [#("membership", membership_changes(recent)), ..rows]
  }
  let empty = case string.starts_with(m.room, "game-") {
    True ->
      "Players and spectators share the last 50 messages from the past seven days."
    False ->
      case m.rooms {
        [room, ..]
          if room.id == m.room
          && room.status == "waiting"
          && m.can_send
          && m.status == chat.Online
        ->
          "You can send the first message now. Keep this site open for live replies."
        _ -> "No messages yet."
      }
  }
  html.div(
    [
      attr.class("flex flex-col flex-1 min-w-0 min-h-0 gap-1"),
      attr.attribute("data-ui", "chat-thread"),
      attr.attribute("data-filtered", case m.search == "" {
        True -> "false"
        False -> "true"
      }),
    ],
    [
      case m.more, m.first {
        True, _ if !m.editing && m.options ->
          ui.quiet_action(
            "Load earlier messages",
            "Load earlier messages",
            chat.Change("older", "", ""),
          )
        _, first if first != "" && m.options ->
          ui.quiet_action(
            "Jump to first unread",
            "Jump to first unread",
            chat.Jump,
          )
        _, _ -> element.none()
      },
      ui.chat_log(
        case m.search {
          "" -> empty
          _ -> "No matching messages."
        },
        list.append(
          list.map(m.outbox, fn(o) {
            outgoing(o, m.can_send && m.status == chat.Online)
          }),
          rows,
        ),
      ),
      html.span([attr.class("sr-only"), attr.role("status")], [
        html.text(typing_label(m)),
      ]),
      case m.away && m.search == "" && !m.options && !m.editing {
        True ->
          ui.latest_button(
            case m.rooms {
              [room] -> room.unread
              _ -> 0
            },
            chat.Latest,
          )
        False -> element.none()
      },
      case
        m.can_send
        && m.reply_to != ""
        && !m.editing
        && m.attachment == chat.Empty
      {
        True ->
          html.div([attr.class("flex items-center gap-2 min-w-0")], [
            case
              list.find(m.posts, fn(post) {
                post.seq == m.reply_to && !post.details.deleted
              })
            {
              Ok(p) ->
                ui.reply_link(
                  p.name,
                  string.slice(p.text, 0, 120),
                  chat.Original(p.seq),
                )
              Error(_) -> ui.help_text("Replying to an earlier message")
            },
            ui.quiet_action("Cancel", "Cancel reply", chat.ReplyTo("")),
          ])
        False -> element.none()
      },
      case m.can_send {
        True -> chat_index.composer(m)
        False -> element.none()
      },
    ],
  )
}

/// The game controls access. Players and authorized spectators share one room.
pub fn game(m: chat.Model) -> Element(chat.Msg) {
  html.div([attr.class("relative flex flex-col flex-1 min-h-[10rem]")], [
    case m.rooms {
      [] -> element.none()
      _ -> thread(m)
    },
    html.div([attr.class("absolute inset-x-0 top-0 bg-zinc-900")], [
      chat_index.feedback(m),
    ]),
  ])
}

fn typing_label(m: chat.Model) -> String {
  case m.typers {
    [] -> ""
    [#(_, ""), ..] -> "Typing…"
    [#(_, name)] -> name <> " is typing…"
    [#(_, a), #(_, b)] -> a <> " and " <> b <> " are typing…"
    _ -> int.to_string(list.length(m.typers)) <> " people are typing…"
  }
}

fn delivery(m: chat.Model, r: chat.Room) -> Element(chat.Msg) {
  let label = case r.status, r.notification {
    "closed", _ -> "Reopen and notify jst"
    "inactive", _ -> "Notify jst"
    _, _ -> "Retry notification"
  }
  case r.can_notify, r.status, r.notification {
    _, _, "publishing" -> ui.help_text("Notifying jst…")
    True, _, _ ->
      ui.flex_between(
        ui.help_text(case r.notification {
          "unconfirmed" if r.status != "closed" ->
            "Couldn’t confirm the jst notification."
          _ -> "New responders can read this chat’s history."
        }),
        case m.pending == "" && m.status == chat.Online {
          True -> ui.quiet_action(label, label, chat.NotifyAgain)
          False -> ui.help_text("Please wait…")
        },
      )
    _, "inactive", _ ->
      ui.flex_between(
        ui.help_text("Nobody else is in this chat."),
        case r.invite_slots > 0 && !m.options {
          True ->
            ui.quiet_action("Invite people", "Invite people", chat.NewChat)
          False -> element.none()
        },
      )
    _, "waiting", "unconfirmed" ->
      ui.help_text("Couldn’t confirm the jst notification.")
    _, _, _ -> element.none()
  }
}

fn conversation(m: chat.Model, r: chat.Room) -> Element(chat.Msg) {
  let state = case m.status, m.pending {
    chat.Online, "" -> ui.ButtonStateNormal
    _, _ -> ui.ButtonStateDisabled
  }
  case r.status {
    _ if m.picker != "" -> chat_index.picker(m)
    "claim" ->
      ui.card_with_title("guest-chat", "Keep this guest chat?", [
        ui.content_container([
          ui.help_text(
            "Move this conversation and its retained messages to your signed-in account. Signing out will no longer give this browser guest access to it.",
          ),
          ui.button_on_click(
            "Move chat to my account",
            ui.ColorTeal,
            state,
            chat.Change("claim", "", ""),
          ),
        ]),
      ])
    "request" ->
      ui.card_with_title("answer", "Answer this request", [
        ui.content_container([
          ui.help_text("Requested by " <> r.name),
          ui.help_text(
            "Join to read and reply. Only one person can answer this request.",
          ),
          ui.button_on_click("Join chat", ui.ColorPink, state, chat.Respond),
        ]),
      ])
    _ ->
      html.div([attr.class("flex flex-col flex-1 min-h-0 min-w-0")], [
        case m.options {
          True -> tools(m, r)
          False -> element.none()
        },
        html.div([attr.class("shrink-0 max-h-[45dvh] overflow-y-auto")], [
          delivery(m, r),
          case r.transfer {
            "approve" ->
              ui.card_with_title("transfer", "Allow a different responder?", [
                ui.help_text(
                  "Your responder has requested a transfer. If you agree, they lose access and the next responder can read this chat, including earlier messages and files.",
                ),
                ui.flex_between(
                  ui.button_on_click(
                    "Decline",
                    ui.ColorNeutral,
                    state,
                    chat.Change("cancel", "", ""),
                  ),
                  ui.button_on_click(
                    "Allow transfer",
                    ui.ColorTeal,
                    state,
                    chat.Change("accept", "", ""),
                  ),
                ),
              ])
            "offered" ->
              ui.flex_between(
                ui.help_text("Waiting for permission to transfer."),
                ui.quiet_action(
                  "Cancel transfer",
                  "Cancel transfer",
                  chat.Change("cancel", "", ""),
                ),
              )
            _ -> element.none()
          },
          case m.confirming && m.can_close {
            True ->
              ui.card_with_title("close-chat", "End this chat?", [
                ui.content_container([
                  ui.help_text("You can still read messages until they expire."),
                  ui.flex_between(
                    ui.button_on_click(
                      "Cancel",
                      ui.ColorNeutral,
                      ui.ButtonStateNormal,
                      chat.CancelClose,
                    ),
                    ui.button_on_click(
                      "End chat",
                      ui.ColorRed,
                      state,
                      chat.Close,
                    ),
                  ),
                ]),
              ])
            False -> element.none()
          },
        ]),
        thread(m),
      ])
  }
}

/// Reserve the full viewport only for conversations that can display messages.
pub fn active(m: chat.Model) -> Bool {
  case m.rooms {
    [r, ..] if r.id == m.room && r.status != "request" && r.status != "claim" ->
      True
    _ -> False
  }
}

/// Bring navigation and presence into the same row on small screens.
pub fn header(m: chat.Model, unread: Int) -> Element(chat.Msg) {
  case m.rooms {
    [r, ..] -> {
      let presence = case list.length(r.participants) {
        n if n > 2 -> int.to_string(n) <> " people"
        _ -> m.presence
      }
      let #(status, color) = case r.status, m.typers != [], presence {
        _, _, _ if m.picker != "" -> #("Invite people", ui.ColorTeal)
        "inactive", _, _ -> #("No recipients", ui.ColorOrange)
        "closed", _, _ -> #("Closed", ui.ColorNeutral)
        "waiting", _, _ -> #("Waiting for a reply", ui.ColorOrange)
        "pending", _, _ -> #("Invitation sent", ui.ColorOrange)
        _, True, _ -> #(typing_label(m), ui.ColorTeal)
        _, _, "Online" -> #("Online", ui.ColorGreen)
        _, _, other -> #(other, ui.ColorNeutral)
      }
      ui.conversation_header(
        routes.to_string(routes.Chat),
        unread,
        r.peer,
        status,
        color,
        m.options,
        case m.editing || m.picker != "" {
          True -> None
          False -> Some(chat.Options)
        },
      )
    }
    [] -> element.none()
  }
}

/// A conversation mounts only the selected room's authorized history.
pub fn view(m: chat.Model) -> List(Element(chat.Msg)) {
  [
    case active(m) {
      True -> element.none()
      False ->
        ui.flex_between(
          ui.page_title("Chat", "chat-room-title"),
          ui.button_link(
            "All chats",
            routes.to_string(routes.Chat),
            ui.ColorNeutral,
            False,
          ),
        )
    },
    chat_index.feedback(m),
    case m.rooms {
      [r, ..] if r.id == m.room -> conversation(m, r)
      _ -> element.none()
    },
  ]
}
