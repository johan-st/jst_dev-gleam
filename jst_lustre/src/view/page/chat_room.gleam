import chat
import gleam/int
import gleam/list
import gleam/option.{None}
import lustre/attribute as attr
import lustre/element.{type Element}
import lustre/element/html
import routes
import view/page/chat_index
import view/ui

fn message(p: chat.Post) -> Element(chat.Msg) {
  let #(who, color, align) = case p.mine {
    True -> #("You", ui.ColorTeal, "self-end")
    False -> #("Reply", ui.ColorNeutral, "self-start")
  }
  html.div(
    [
      attr.class(
        "max-w-[90%] break-words whitespace-pre-wrap space-y-1 " <> align,
      ),
    ],
    [
      case p.role {
        "" -> ui.help_text(who <> " · " <> chat.clock(p.at))
        _ -> {
          let name = case p.mine {
            True -> "You · " <> p.name
            False -> p.name
          }
          html.div([attr.class("flex flex-wrap items-center gap-2")], [
            case p.role {
              "spectator" -> ui.status_badge("Spectator", ui.ColorOrange)
              "defenders" -> ui.status_badge("Defenders", ui.ColorTeal)
              _ -> ui.status_badge("Attackers", ui.ColorPink)
            },
            ui.help_text(name <> " · " <> chat.clock(p.at)),
          ])
        }
      },
      ui.notice(p.text, color, False, None),
      case p.role {
        "" ->
          ui.button_on_click(
            "Report message",
            ui.ColorNeutral,
            ui.ButtonStateNormal,
            chat.Report(p.seq),
          )
        _ -> element.none()
      },
    ],
  )
}

fn thread(m: chat.Model) -> Element(chat.Msg) {
  ui.content_container([
    case m.posts {
      [] -> ui.help_text("No messages yet.")
      posts ->
        html.div(
          [
            attr.attribute("role", "log"),
            attr.attribute("aria-label", "Conversation"),
            attr.class(
              "flex flex-col-reverse gap-3 max-h-[42vh] overflow-y-auto",
            ),
          ],
          list.map(posts, message),
        )
    },
    case m.typing {
      True -> ui.help_text("Typing…")
      False -> element.none()
    },
    case m.can_send {
      True -> chat_index.composer(m)
      False -> element.none()
    },
    ui.help_text("Showing up to 50 messages from the last seven days."),
  ])
}

/// Game rooms share the chat log and composer, with access managed by the game.
pub fn game(m: chat.Model) -> Element(chat.Msg) {
  let badge = case m.unread {
    0 -> element.none()
    count -> ui.status_badge(int.to_string(count) <> " unread", ui.ColorOrange)
  }
  ui.disclosure("Room chat", ui.WithBadge(badge), m.expanded, chat.Toggle, [
    ui.content_container([
      chat_index.feedback(m),
      case m.rooms {
        [] -> element.none()
        _ ->
          ui.content_container([
            ui.help_text(
              "Players and spectators can read this chat across rematches.",
            ),
            thread(m),
          ])
      },
    ]),
  ])
}

fn conversation(m: chat.Model, r: chat.Room) -> Element(chat.Msg) {
  let state = case m.status, m.pending {
    chat.Online, "" -> ui.ButtonStateNormal
    _, _ -> ui.ButtonStateDisabled
  }
  case r.status {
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
      ui.content_container([
        ui.flex_between(
          chat_index.badge(r.status),
          case m.can_close && !m.confirming {
            True ->
              ui.button_on_click(
                "Close chat",
                ui.ColorNeutral,
                state,
                chat.ConfirmClose,
              )
            False -> element.none()
          },
        ),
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
                  ui.button_on_click("End chat", ui.ColorRed, state, chat.Close),
                ),
              ]),
            ])
          False -> element.none()
        },
        ui.help_text("Requested by " <> r.name),
        thread(m),
        case r.status {
          "closed" -> element.none()
          _ ->
            ui.button_on_click(
              "Report room",
              ui.ColorNeutral,
              state,
              chat.Report(""),
            )
        },
      ])
  }
}

/// A conversation mounts only the selected room's authorized history.
pub fn view(m: chat.Model) -> List(Element(chat.Msg)) {
  [
    ui.flex_between(
      ui.page_title("Chat", "chat-room-title"),
      ui.button_link(
        "All chats",
        routes.to_string(routes.Chat),
        ui.ColorNeutral,
        False,
      ),
    ),
    chat_index.feedback(m),
    case m.rooms {
      [r, ..] if r.id == m.room -> conversation(m, r)
      _ -> element.none()
    },
  ]
}
