import chat
import gleam/list
import gleam/option.{None, Some}
import gleam/string
import lustre/attribute as attr
import lustre/element.{type Element}
import lustre/element/html
import routes
import view/page/chat_index
import view/ui

fn message(p: chat.Post) -> Element(chat.Msg) {
  let name = case p.mine, p.name {
    True, "" -> "You"
    True, name -> "You · " <> name
    False, "" -> "Reply"
    False, name -> name
  }
  let badge = case p.role {
    "spectator" -> ui.status_badge("Spectator", ui.ColorOrange)
    "defenders" -> ui.status_badge("Defenders", ui.ColorTeal)
    "attackers" -> ui.status_badge("Attackers", ui.ColorPink)
    _ -> element.none()
  }
  let report = case p.role {
    "" -> Some(chat.Report(p.seq))
    _ -> None
  }
  ui.chat_message(name, p.mine, chat.clock(p.at), badge, p.text, report)
}

/// One compact log and composer, with the parent controlling the available height.
pub fn thread(m: chat.Model) -> Element(chat.Msg) {
  let empty = case string.starts_with(m.room, "game-") {
    True ->
      "Players and spectators share the last 50 messages from the past seven days."
    False -> "No messages yet."
  }
  html.div(
    [
      attr.class("flex flex-col flex-1 min-w-0 min-h-0 gap-2"),
      attr.attribute("data-ui", "chat-thread"),
    ],
    [
      ui.chat_log(empty, list.map(m.posts, fn(p) { #(p.seq, message(p)) })),
      html.span([attr.class("sr-only"), attr.role("status")], [
        html.text(case m.typing {
          True -> "Typing…"
          False -> ""
        }),
      ]),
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
      ui.card("conversation", [
        html.div([attr.class("space-y-3")], [
          html.div(
            [attr.class("flex flex-wrap gap-2 items-center justify-between")],
            [
              html.div(
                [
                  attr.class(
                    "flex flex-wrap gap-2 items-center min-w-0 [overflow-wrap:anywhere]",
                  ),
                ],
                [
                  chat_index.badge(r.status),
                  ui.help_text("Requested by " <> r.name),
                ],
              ),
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
            ],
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
          html.div([attr.class("flex flex-col h-[clamp(15rem,42dvh,23rem)]")], [
            thread(m),
          ]),
          html.div(
            [attr.class("flex flex-wrap items-center justify-between gap-2")],
            [
              html.p([attr.class("text-xs text-zinc-400")], [
                html.text("Last 50 messages · 7 days"),
              ]),
              case r.status, state {
                "closed", _ -> element.none()
                _, ui.ButtonStateNormal ->
                  ui.quiet_action("Report room", "Report room", chat.Report(""))
                _, _ -> element.none()
              },
            ],
          ),
        ]),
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
