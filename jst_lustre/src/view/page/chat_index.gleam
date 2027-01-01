import chat
import gleam/int
import gleam/list
import gleam/option.{None, Some}
import gleam/string
import lustre/attribute as attr
import lustre/element.{type Element}
import lustre/element/html
import routes
import view/ui

fn file_size(bytes: Int) -> String {
  case bytes {
    n if n < 1024 -> int.to_string(n) <> " B"
    n if n < 1_048_576 -> int.to_string({ n + 1023 } / 1024) <> " KiB"
    n -> {
      let tenths = { n * 10 + 524_288 } / 1_048_576
      int.to_string(tenths / 10) <> "." <> int.to_string(tenths % 10) <> " MiB"
    }
  }
}

fn attachment(m: chat.Model, file: chat.Selection) -> Element(chat.Msg) {
  let ext = case file.name |> string.split(".") |> list.last {
    Ok(value) if value != file.name && value != "" ->
      string.uppercase(string.slice(value, 0, 5)) <> " · "
    _ -> ""
  }
  let detail = case file.resized_from {
    0 -> ext <> file_size(file.bytes)
    original ->
      "Resized · " <> file_size(original) <> " → " <> file_size(file.bytes)
  }
  let state = case m.status {
    chat.Online -> ui.ButtonStateNormal
    _ -> ui.ButtonStateDisabled
  }
  let #(label, state, error) = case file.state {
    chat.Inspecting -> #("Preparing…", ui.ButtonStateDisabled, "")
    chat.Uploading -> #("Sending…", ui.ButtonStatePending, "")
    chat.Rejected(error) -> #("", ui.ButtonStateDisabled, error)
    chat.UploadFailed(error) -> #("Retry", state, error)
    chat.FileReady -> #("Send file", state, "")
  }
  ui.attachment_confirmation(
    file.name,
    detail,
    file.preview,
    error,
    label,
    state,
    chat.CancelFile,
    chat.Upload,
  )
}

/// Show one action for the current draft or file.
pub fn composer(m: chat.Model) -> Element(chat.Msg) {
  case m.attachment {
    chat.Chosen(file) ->
      html.div([attr.class("shrink-0")], [attachment(m, file)])
    chat.Empty if m.editing ->
      html.div([attr.class("shrink-0")], [
        ui.edit_message_form(
          m.editor,
          chat.EditText,
          case m.pending, chat.can_save_edit(m) {
            "", True -> ui.ButtonStateNormal
            "", False -> ui.ButtonStateDisabled
            _, _ -> ui.ButtonStatePending
          },
          chat.SaveEdit,
          chat.CancelEdit,
        ),
      ])
    chat.Empty -> text_composer(m)
  }
}

/// Both the request and message forms use the catalog's native submit controls.
fn text_composer(m: chat.Model) -> Element(chat.Msg) {
  let limit = case m.room {
    "" -> 120
    _ -> 4096
  }
  let bytes = string.byte_size(string.trim(m.draft))
  let state = case m.pending, chat.can_submit(m) {
    "", True -> ui.ButtonStateNormal
    "", False -> ui.ButtonStateDisabled
    _, _ -> ui.ButtonStatePending
  }
  html.div([attr.class("shrink-0 relative")], [
    case m.room {
      "" ->
        ui.inline_form(
          "Your name (optional)",
          "Name (optional)",
          m.draft,
          chat.Changed,
          "Start chat",
          state,
          chat.Submit,
        )
      _ ->
        html.div([], [
          html.div([attr.class("flex gap-1 items-end")], [
            case string.starts_with(m.room, "game-") {
              False ->
                html.div([attr.class("py-0.5")], [ui.file_picker(chat.Pick)])
              True -> element.none()
            },
            html.div([attr.class("flex-1 min-w-0")], [
              ui.message_form(
                "Write a message",
                m.draft,
                chat.Changed,
                state,
                chat.Submit,
              ),
            ]),
          ]),
          case bytes > 3584 {
            True ->
              html.div(
                [attr.class("text-right text-xs text-zinc-400 tabular-nums")],
                [html.text(int.to_string(bytes) <> " / 4096 B")],
              )
            False -> element.none()
          },
        ])
    },
    case bytes > limit, chat.outbox_full(m) {
      False, False -> element.none()
      too_long, _ ->
        html.div(
          [
            attr.role("alert"),
            attr.class("absolute bottom-full inset-x-0 bg-zinc-900 p-1"),
          ],
          [
            ui.help_text(case too_long, m.room {
              True, "" -> "Use a shorter name or leave it blank."
              True, _ -> "Shorten your message to 4096 bytes or less."
              False, _ ->
                "Wait for messages to send, or retry or discard an unconfirmed message."
            }),
          ],
        )
    },
  ])
}

/// Feedback shared by both chat routes.
pub fn feedback(m: chat.Model) -> Element(chat.Msg) {
  case m.status, m.error {
    chat.Loading, "" -> ui.loading_state("Opening chat", None, ui.ColorTeal)
    chat.Offline, error ->
      html.div([attr.role("status")], [
        ui.notice(
          case error {
            "" -> "Connection lost. Reconnecting…"
            _ -> error
          },
          ui.ColorOrange,
          False,
          None,
        ),
      ])
    chat.Denied, error ->
      html.div([attr.role("alert")], [
        ui.notice(
          case error, m.room {
            "", "" -> "Chat isn’t available for this account."
            "", _ -> "This chat is unavailable."
            message, _ -> message
          },
          ui.ColorRed,
          False,
          None,
        ),
      ])
    _, "" -> element.none()
    _, error ->
      html.div([attr.role("alert")], [
        ui.notice(error, ui.ColorOrange, False, None),
      ])
  }
}

/// Room status is derived from the server's view for this particular viewer.
pub fn badge(status: String) -> Element(chat.Msg) {
  case status {
    "invited" -> ui.status_badge("Invitation", ui.ColorPink)
    "inactive" -> ui.status_badge("No recipients", ui.ColorNeutral)
    "pending" -> ui.status_badge("Invitation sent", ui.ColorOrange)
    "closed" -> ui.status_badge("Closed", ui.ColorNeutral)
    "waiting" -> ui.status_badge("Waiting for a reply", ui.ColorOrange)
    "request" -> ui.status_badge("New request", ui.ColorPink)
    _ -> ui.status_badge("Open", ui.ColorTeal)
  }
}

/// Use the same people search to start a new chat or invite into this one.
pub fn picker(m: chat.Model) -> Element(chat.Msg) {
  let count = list.length(m.selected_members)
  let limit = chat.slots(m)
  let existing = m.room != ""
  let query = string.lowercase(string.trim(m.filter))
  let matches =
    list.filter(option.unwrap(m.members, []), fn(member) {
      string.contains(string.lowercase(member.username), query)
    })
  let state = case m.pending, count {
    "", 0 -> ui.ButtonStateDisabled
    "", n if n > limit -> ui.ButtonStateDisabled
    "", _ -> ui.ButtonStateNormal
    _, _ -> ui.ButtonStatePending
  }
  let fields = [
    case existing {
      True ->
        ui.help_text(
          "People who join can read this chat’s history, including files and edits.",
        )
      False ->
        ui.help_text("Start a separate conversation with an empty history.")
    },
    case m.members {
      None if m.pending != "" ->
        ui.loading_state("Loading people", None, ui.ColorTeal)
      None -> ui.quiet_action("Reload people", "Reload people", chat.NewChat)
      Some([]) -> ui.help_text("No public accounts are available.")
      Some(members) ->
        html.div([attr.class("grid gap-2 min-w-0")], [
          ui.form_input(
            "Find people",
            m.filter,
            "Search by username",
            "search",
            False,
            None,
            chat.FilterMembers,
          ),
          html.div(
            [
              attr.class(
                "max-h-[36dvh] overflow-y-auto grid justify-items-start gap-1 [overflow-wrap:anywhere]",
              ),
            ],
            case matches {
              [] -> [ui.help_text("No matching people.")]
              _ ->
                list.map(matches, fn(member) {
                  let checked = list.contains(m.selected_members, member.key)
                  ui.form_checkbox(
                    member.username,
                    "participant-" <> member.username,
                    m.pending == "" && { count < limit || checked },
                    checked,
                    fn(on) { chat.ChooseMember(member.key, on) },
                  )
                })
            },
          ),
          ui.help_text(case count {
            0 if existing -> "Places available · " <> int.to_string(limit)
            0 -> "Choose one person or up to seven for a group."
            _ ->
              "Selected \u{b7} "
              <> string.join(
                list.map(
                  list.filter(members, fn(member) {
                    list.contains(m.selected_members, member.key)
                  }),
                  fn(member) { member.username },
                ),
                ", ",
              )
          }),
        ])
    },
  ]
  let actions =
    ui.flex_between(
      case m.pending != "" && count > 0 {
        True -> element.none()
        False ->
          ui.quiet_action(
            "Cancel",
            case existing {
              True -> "Cancel invitation"
              False -> "Cancel new chat"
            },
            chat.CancelNew,
          )
      },
      ui.button_on_click(
        case count {
          n if n > 1 -> "Invite " <> int.to_string(n) <> " people"
          _ if existing -> "Send invitation"
          _ -> "Start chat"
        },
        ui.ColorTeal,
        state,
        chat.Invite,
      ),
    )
  case existing {
    True ->
      html.div([attr.class("flex flex-col min-h-0 gap-3")], [
        html.div(
          [
            attr.class(
              "min-h-0 overflow-y-auto grid gap-3 px-1 [overflow-wrap:anywhere]",
            ),
          ],
          fields,
        ),
        html.div([attr.class("shrink-0")], [actions]),
      ])
    False ->
      ui.card_with_title("new-chat", "New chat", [
        ui.content_container(list.append(fields, [actions])),
      ])
  }
}

fn room_actions(m: chat.Model, r: chat.Room) -> Element(chat.Msg) {
  case r.status {
    "invited" -> {
      let state = case m.pending == "" && m.status == chat.Online {
        True -> ui.ButtonStateNormal
        False -> ui.ButtonStateDisabled
      }
      html.div([attr.class("flex flex-wrap gap-2")], [
        ui.button_on_click(
          "Accept",
          ui.ColorTeal,
          state,
          chat.Answer(r.id, True),
        ),
        ui.button_on_click(
          "Decline",
          ui.ColorNeutral,
          state,
          chat.Answer(r.id, False),
        ),
      ])
    }
    _ ->
      ui.button_link(
        "Open chat",
        routes.to_string(routes.ChatRoom(r.id)),
        ui.ColorTeal,
        False,
      )
  }
}

/// Show the private directory and outstanding requests available to this viewer.
pub fn view(m: chat.Model) -> List(Element(chat.Msg)) {
  let rooms =
    list.map(list.filter(m.rooms, fn(r) { r.archived == m.archived }), fn(r) {
      ui.card(r.id, [
        html.div(
          [attr.class("flex flex-wrap gap-3 justify-between items-center")],
          [
            html.div(
              [
                attr.class(
                  "min-w-0 grid justify-items-start gap-1 [overflow-wrap:anywhere]",
                ),
              ],
              [
                html.div([attr.class("flex flex-wrap gap-2 items-center")], [
                  badge(r.status),
                  case r.muted {
                    True -> ui.status_badge("Muted", ui.ColorNeutral)
                    False -> element.none()
                  },
                  case r.unread > 0 {
                    True ->
                      ui.status_badge(
                        int.to_string(r.unread) <> " unread",
                        ui.ColorPink,
                      )
                    False -> element.none()
                  },
                ]),
                ui.help_text(case r.status, r.kind, r.peer {
                  "invited", "group", _ -> "Group chat from " <> r.name
                  "invited", _, _ -> "Chat from " <> r.name
                  _, _, "" -> "Requested by " <> r.name
                  _, _, name -> name
                }),
                case r.at > 0 {
                  True ->
                    html.div([attr.class("min-w-0 max-w-full")], [
                      html.p([attr.class("text-sm truncate")], [
                        html.text(r.preview),
                      ]),
                      ui.help_text(chat.date(r.at) <> " · " <> chat.clock(r.at)),
                    ])
                  False -> element.none()
                },
              ],
            ),
            room_actions(m, r),
          ],
        ),
      ])
    })
  [
    ui.flex_between(
      ui.page_title("Chat", "chat-title"),
      case
        m.can_invite
        && m.picker == ""
        && m.pending == ""
        && m.status == chat.Online
      {
        True ->
          ui.button_on_click(
            "New chat",
            ui.ColorTeal,
            ui.ButtonStateNormal,
            chat.NewChat,
          )
        False -> element.none()
      },
    ),
    feedback(m),
    case m.can_request {
      True if m.can_invite && m.picker != "" -> picker(m)
      True if !m.can_invite ->
        ui.button_link(
          "Start a guest chat",
          routes.to_string(routes.Notifications),
          ui.ColorTeal,
          False,
        )
      _ -> element.none()
    },
    case list.any(m.rooms, fn(r) { r.archived }) || m.archived {
      True ->
        ui.quiet_action(
          case m.archived {
            True -> "Back to inbox"
            False -> "Archived chats"
          },
          "Toggle archived chats",
          chat.ShowArchived,
        )
      False -> element.none()
    },
    case rooms, m.status {
      [], _ if m.picker != "" -> element.none()
      [], chat.Online if m.archived -> ui.help_text("No archived chats.")
      [], chat.Online -> ui.help_text("No conversations yet.")
      _, _ -> html.div([attr.class("space-y-4")], rooms)
    },
  ]
}
