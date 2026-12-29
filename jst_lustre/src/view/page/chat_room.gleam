import chat.{type ChatMessage}
import gleam/list
import gleam/option.{type Option, None, Some}
import gleam/string
import lustre/element.{type Element}
import sync
import view/ui

/// Show only the selected room's messages from the shared chat subscription.
pub fn view(
  room_id room_id: String,
  messages messages: sync.Subscription(ChatMessage),
  user_name user_name: Option(String),
  name_input input: String,
  on_name_change on_change: fn(String) -> msg,
  on_set_name on_join: msg,
) -> List(Element(msg)) {
  let name = string.trim(input)
  let join = case user_name {
    None ->
      ui.card("join-chat", [
        ui.action_form(on_join, [
          ui.form_input(
            "Your name",
            input,
            "Your name",
            "text",
            True,
            None,
            on_change,
          ),
          ui.submit("Join Chat", ui.ColorTeal, case name {
            "" -> ui.ButtonStateDisabled
            _ -> ui.ButtonStateNormal
          }),
        ]),
      ])
    Some(joined) ->
      ui.notice("Joined as " <> joined, ui.ColorGreen, False, None)
  }
  let items =
    messages.data
    |> list.filter(fn(message) { message.room_id == room_id })
    |> list.map(fn(message) {
      ui.card(message.id, [
        ui.help_text("User " <> message.user_id),
        ui.simple_paragraph(message.content),
      ])
    })
  [
    ui.page_title("Chat room", "chat-room-title"),
    ui.content_container([ui.help_text(room_id), join, ..items]),
  ]
}
