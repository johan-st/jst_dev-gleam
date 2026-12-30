import chat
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
      ui.help_text(who <> " · " <> chat.clock(p.at)),
      ui.notice(p.text, color, False, None),
      ui.button_on_click(
        "Report message",
        ui.ColorNeutral,
        ui.ButtonStateNormal,
        chat.Report(p.seq),
      ),
    ],
  )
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
        case m.typing && r.status == "open" {
          True -> ui.help_text("Typing…")
          False -> element.none()
        },
        case m.can_send {
          True -> chat_index.composer(m)
          False -> element.none()
        },
        ui.help_text("Showing up to 50 messages from the last seven days."),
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
