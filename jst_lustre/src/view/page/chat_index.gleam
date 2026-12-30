import chat
import gleam/list
import gleam/option.{None}
import gleam/string
import lustre/attribute as attr
import lustre/element.{type Element}
import lustre/element/html
import routes
import view/ui

/// Both the request and message forms use the catalog's native submit controls.
pub fn composer(m: chat.Model) -> Element(chat.Msg) {
  let #(label, hint, action, limit) = case m.room, m.typing {
    "", _ -> #("Your name", "How should we address you?", "Request chat", 120)
    _, True -> #("Message", "Typing…", "Send", 4096)
    _, _ -> #("Message", "Write a message", "Send", 4096)
  }
  let state = case m.pending, chat.can_submit(m) {
    "", True -> ui.ButtonStateNormal
    "", False -> ui.ButtonStateDisabled
    _, _ -> ui.ButtonStatePending
  }
  html.div([attr.class("shrink-0 relative")], [
    ui.inline_form(
      label,
      hint,
      m.draft,
      chat.Changed,
      action,
      state,
      chat.Submit,
    ),
    case string.byte_size(string.trim(m.draft)) > limit {
      True ->
        html.div(
          [
            attr.role("alert"),
            attr.class("absolute bottom-full inset-x-0 bg-zinc-900 p-1"),
          ],
          [ui.help_text("Please shorten your entry.")],
        )
      False -> element.none()
    },
  ])
}

/// Feedback shared by both chat routes.
pub fn feedback(m: chat.Model) -> Element(chat.Msg) {
  case m.status, m.error {
    chat.Loading, _ -> ui.loading_state("Opening chat", None, ui.ColorTeal)
    chat.Offline, _ ->
      ui.notice("Connection lost. Reconnecting…", ui.ColorOrange, False, None)
    chat.Denied, _ ->
      ui.notice("This chat is unavailable.", ui.ColorRed, False, None)
    _, "" -> element.none()
    _, error -> ui.notice(error, ui.ColorOrange, False, None)
  }
}

/// Room status is derived from the server's view for this particular viewer.
pub fn badge(status: String) -> Element(chat.Msg) {
  case status {
    "closed" -> ui.status_badge("Closed", ui.ColorNeutral)
    "waiting" -> ui.status_badge("Waiting for a reply", ui.ColorOrange)
    "request" -> ui.status_badge("New request", ui.ColorPink)
    _ -> ui.status_badge("Open", ui.ColorTeal)
  }
}

/// Show the private directory and outstanding requests available to this viewer.
pub fn view(m: chat.Model) -> List(Element(chat.Msg)) {
  let rooms =
    list.map(m.rooms, fn(r) {
      ui.card(r.id, [
        html.div([attr.class("flex gap-3 justify-between items-center")], [
          html.div(
            [
              attr.class(
                "min-w-0 grid justify-items-start gap-1 [overflow-wrap:anywhere]",
              ),
            ],
            [badge(r.status), ui.help_text("Requested by " <> r.name)],
          ),
          html.div([attr.class("shrink-0")], [
            ui.button_link(
              "Open chat",
              routes.to_string(routes.ChatRoom(r.id)),
              ui.ColorTeal,
              False,
            ),
          ]),
        ]),
      ])
    })
  [
    ui.page_title("Chat", "chat-title"),
    feedback(m),
    case m.can_request {
      True ->
        ui.card_with_title("new-chat", "Start a private conversation", [
          ui.content_container([
            ui.help_text(
              "Only you and the person who answers can read your messages. Messages expire after seven days.",
            ),
            composer(m),
          ]),
        ])
      False -> element.none()
    },
    case rooms, m.status {
      [], chat.Online -> ui.help_text("No conversations yet.")
      _, _ -> html.div([attr.class("space-y-4")], rooms)
    },
  ]
}
