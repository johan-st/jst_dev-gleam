import chat.{type ChatRoom}
import gleam/dict
import gleam/list
import lustre/element.{type Element}
import routes
import sync
import view/ui

/// List rooms from the live feed and let people request a new room.
pub fn view(
  rooms kv_rooms: sync.KV(String, ChatRoom),
  on_request_chat on_request_chat: msg,
) -> List(Element(msg)) {
  let rooms =
    kv_rooms.data
    |> dict.values
    |> list.map(fn(room) {
      ui.card_with_title(room.id, room.name, [
        ui.content_container([
          ui.help_text(case room.public {
            True -> "Public · " <> room.id
            False -> "Private · " <> room.id
          }),
          ui.button_link(
            "Open room →",
            routes.to_string(routes.ChatRoom(room.id)),
            ui.ColorPink,
            False,
          ),
        ]),
      ])
    })
  [
    ui.page_title("Chat Rooms", "chat-rooms-title"),
    ui.button_on_click(
      "Request Chat",
      ui.ColorPink,
      ui.ButtonStateNormal,
      on_request_chat,
    ),
    ui.content_container(rooms),
  ]
}
