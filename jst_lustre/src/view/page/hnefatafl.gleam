//// Private game lobby, live board, and read-only timeline.

import games/board
import games/hnefatafl as game
import games/lobby
import gleam/int
import gleam/list
import gleam/option.{None, Some}
import gleam/result
import gleam/string
import lustre/attribute as a
import lustre/element.{type Element}
import lustre/element/html as h
import lustre/element/svg
import lustre/event
import session
import view/ui

fn text(value: String) -> Element(msg) {
  h.text(value)
}

fn note(value: String) -> Element(msg) {
  h.p([a.class("text-sm text-zinc-400 leading-relaxed")], [text(value)])
}

fn heading(value: String) -> Element(msg) {
  h.h2([a.class("text-lg font-semibold")], [text(value)])
}

fn game_status(status: String) -> #(String, ui.Color, String) {
  case status {
    "turn" -> #("Your turn", ui.ColorTeal, "Play")
    "playing" -> #("Opponent’s turn", ui.ColorNeutral, "Open")
    "sent" -> #("Invitation sent", ui.ColorOrange, "Open")
    "rematch" -> #("Rematch requested", ui.ColorTeal, "Respond")
    "offered" -> #("Rematch offered", ui.ColorNeutral, "Open")
    "won" -> #("You won", ui.ColorTeal, "Replay")
    "lost" -> #("You lost", ui.ColorNeutral, "Replay")
    "draw" -> #("Draw", ui.ColorNeutral, "Replay")
    _ -> #("Waiting for opponent", ui.ColorOrange, "Open")
  }
}

fn game_row(
  row: lobby.Game,
  pending: String,
  can_join: Bool,
) -> Element(lobby.Msg) {
  let #(status, color, label) = game_status(row.status)
  let title = case row.status, row.other {
    "invitation", name -> "Hnefatafl · From " <> name
    _, "" -> "Hnefatafl"
    "sent", name -> "Hnefatafl · To " <> name
    _, name -> "Hnefatafl · " <> name
  }
  let detail = case row.status {
    "invitation" ->
      case row.role {
        "defenders" -> "Defenders · You move first"
        _ -> "Attackers · Opponent moves first"
      }
    _ ->
      string.capitalise(row.role)
      <> " · Game "
      <> int.to_string(row.round)
      <> " · Room "
      <> row.id
  }
  h.div(
    [
      a.class(
        "flex flex-wrap items-center justify-between gap-3 py-4 first:pt-0 last:pb-0",
      ),
    ],
    [
      h.div([a.class("grid gap-1 min-w-0")], [
        h.p([a.class("font-semibold break-words")], [text(title)]),
        ui.help_text(detail),
        case row.status {
          "invitation" -> ui.help_text("Room " <> row.id)
          _ -> element.none()
        },
      ]),
      h.div([a.class("flex flex-wrap gap-2 items-center")], case row.status {
        "invitation" ->
          case can_join {
            False -> [ui.help_text("Your role cannot join games.")]
            True -> {
              let state = case pending {
                "" -> ui.ButtonStateNormal
                _ -> ui.ButtonStateDisabled
              }
              [
                ui.button_on_click(
                  "Accept",
                  ui.ColorTeal,
                  state,
                  lobby.Reply(row, True),
                ),
                ui.button_on_click(
                  "Decline",
                  ui.ColorNeutral,
                  state,
                  lobby.Reply(row, False),
                ),
              ]
            }
          }
        _ -> [
          ui.status_badge(status, color),
          ui.button_link(
            label,
            "/games/hnefatafl/" <> row.id,
            ui.ColorNeutral,
            False,
          ),
        ]
      }),
    ],
  )
}

fn group(
  title: String,
  rows: List(lobby.Game),
  games: lobby.Model,
  can_join: Bool,
) -> Element(lobby.Msg) {
  case rows {
    [] -> element.none()
    _ ->
      ui.card_with_title(title, title, [
        element.keyed(
          h.div([a.class("divide-y divide-zinc-700")], _),
          list.map(rows, fn(row) {
            #(
              row.id <> "-" <> int.to_string(row.version),
              game_row(row, games.pending, can_join),
            )
          }),
        ),
      ])
  }
}

fn directory(model: game.Model, games: lobby.Model) -> Element(lobby.Msg) {
  let can_join = game.allowed(model, "join")
  case model.auth, game.allowed(model, "live"), games.rows {
    session.Pending, _, _ -> element.none()
    _, False, _ -> ui.help_text("Your role does not allow access to games.")
    _, True, None ->
      case games.error {
        "" -> ui.loading("Loading your games…", ui.ColorTeal)
        _ -> element.none()
      }
    session.Authenticated(_), _, Some([]) ->
      ui.help_text(case game.allowed(model, "create") {
        True ->
          "No games or invitations yet. Start a game and choose a member or share a private link."
        False -> "No games or invitations yet."
      })
    _, _, Some(rows) -> {
      let #(invites, joined) =
        list.partition(rows, fn(row) { row.status == "invitation" })
      let #(now, later) =
        list.partition(joined, fn(row) {
          row.status == "turn" || row.status == "rematch"
        })
      h.div([], [
        case rows, game.allowed(model, "create") {
          [_, _, _, ..], True ->
            ui.button_link("New game", "/games/hnefatafl", ui.ColorTeal, False)
          _, _ -> element.none()
        },
        group("Invitations", invites, games, can_join),
        group("Your games", list.append(now, later), games, can_join),
      ])
    }
  }
}

/// Private invitations and seats share the guest-accessible Games page.
pub fn games(
  model: game.Model,
  games: lobby.Model,
  sign_in: msg,
  wrap: fn(lobby.Msg) -> msg,
) -> Element(msg) {
  h.div([], [
    ui.page_header("Games", None),
    case model.auth {
      session.Unauthenticated ->
        h.div([a.class("flex flex-wrap gap-3 justify-between items-center")], [
          ui.help_text(
            "Play by link as a guest. Sign in to invite members and play across devices.",
          ),
          ui.button_on_click(
            "Sign In",
            ui.ColorTeal,
            ui.ButtonStateNormal,
            sign_in,
          ),
        ])
      _ -> element.none()
    },
    case games.error {
      "" -> element.none()
      reason -> ui.notice(reason, ui.ColorOrange, False, None)
    },
    element.map(directory(model, games), wrap),
  ])
}

/// The short rules preview links to setup without creating an empty room.
pub fn new_game() -> Element(game.Msg) {
  ui.card("hnefatafl", [
    h.a([a.href("/games/hnefatafl"), a.class("hf-feature")], [
      h.div([a.class("space-y-4")], [
        h.div([], [
          h.h2([a.class("text-2xl font-semibold")], [text("Hnefatafl")]),
          h.p([a.class("font-light italic text-zinc-400")], [
            text("Viking chess"),
          ]),
        ]),
        h.div([a.class("flex gap-2")], [
          ui.status_badge("2 players", ui.ColorTeal),
          ui.status_badge("9 × 9", ui.ColorNeutral),
        ]),
        h.p([a.class("text-zinc-300")], [
          text("Guide the king to the edge or command the army closing in."),
        ]),
        h.span([a.class("hf-link inline-block")], [text("Start a game →")]),
      ]),
      h.div([a.class("hf-mini"), a.attribute("aria-hidden", "true")], [
        board.preview(),
      ]),
    ]),
  ])
}

fn side_button(
  side: String,
  desc: String,
  model: game.Model,
) -> Element(game.Msg) {
  let defenders = side == "defenders"
  h.button(
    [
      a.type_("button"),
      a.classes([
        #("hf-side", True),
        #("hf-defenders", defenders),
        #("hf-attackers", !defenders),
      ]),
      a.attribute("aria-pressed", case model.side == side {
        True -> "true"
        False -> "false"
      }),
      event.on_click(game.PickSide(side)),
      a.disabled(model.pending),
    ],
    [
      board.piece(case defenders {
        True -> "D"
        False -> "A"
      }),
      h.span([], [
        h.strong([a.class("block font-semibold")], [
          text(string.capitalise(side)),
        ]),
        h.small([a.class("text-sm text-zinc-300")], [text(desc)]),
      ]),
    ],
  )
}

fn sound_button(enabled: Bool) -> Element(game.Msg) {
  let #(label, pressed, icon) = case enabled {
    True -> #("Sound on", "true", "M15 8a6 6 0 0 1 0 8M18 5a10 10 0 0 1 0 14")
    False -> #("Sound off", "false", "M16 9l6 6m0-6-6 6")
  }
  h.button(
    [
      a.type_("button"),
      a.class("hf-sound"),
      a.attribute("aria-label", "Game sound"),
      a.attribute("aria-pressed", pressed),
      event.on_click(game.ToggleSound),
    ],
    [
      h.svg(
        [
          a.class("w-4 h-4"),
          a.attribute("aria-hidden", "true"),
          a.attribute("viewBox", "0 0 24 24"),
          a.attribute("stroke", "currentColor"),
          a.attribute("stroke-width", "1.8"),
          a.attribute("stroke-linecap", "round"),
          a.attribute("stroke-linejoin", "round"),
          a.attribute("fill", "none"),
        ],
        [svg.path([a.attribute("d", "M3 9h4l5-5v16l-5-5H3z" <> icon)])],
      ),
      text(label),
    ],
  )
}

fn member_field(model: game.Model) -> Element(game.Msg) {
  let options = case model.members {
    game.Available(members) ->
      list.map(members, fn(m) { #(m.username, m.username) })
    _ -> []
  }
  h.div([a.class("grid gap-2 min-w-0")], [
    ui.form_select(
      "Opponent",
      "game-member",
      "username",
      [#("", "Share a player link"), ..options],
      model.username,
      game.Username,
      [a.disabled(model.pending || model.inviting || options == [])],
    ),
    case model.members {
      game.Available([]) ->
        ui.help_text(
          "No other members can play yet. You can still invite a friend by link.",
        )
      game.Unavailable ->
        h.div([a.class("grid gap-2")], [
          ui.help_text(
            "Couldn’t load members. You can still share a player link.",
          ),
          ui.button_on_click(
            "Retry members",
            ui.ColorNeutral,
            ui.ButtonStateNormal,
            game.RetryMembers,
          ),
        ])
      _ -> element.none()
    },
  ])
}

fn create_game(model: game.Model) -> Element(game.Msg) {
  let can_create = game.allowed(model, "create")
  ui.action_form(game.Create, [
    h.div([a.class("grid gap-3")], [
      case game.can_invite(model) {
        True -> member_field(model)
        False -> element.none()
      },
      ui.submit(
        case model.pending, string.trim(model.username) {
          True, _ -> "Creating…"
          False, "" -> "Create private game"
          False, _ -> "Create and invite"
        },
        ui.ColorTeal,
        case model.pending, can_create {
          True, _ -> ui.ButtonStatePending
          _, False -> ui.ButtonStateDisabled
          _, True -> ui.ButtonStateNormal
        },
      ),
      ui.help_text(case can_create, game.can_invite(model) {
        False, _ -> "Your role cannot create games."
        _, True ->
          "Choose a member to reserve their seat, or share a player link after creating the game."
        _, False ->
          "Share the player link with a friend. Your seat stays in this browser."
      }),
    ]),
  ])
}

fn invite_member(model: game.Model, room: game.Room) -> Element(game.Msg) {
  let state = case model.inviting, model.online {
    True, _ -> ui.ButtonStatePending
    _, False -> ui.ButtonStateDisabled
    _, True -> ui.ButtonStateNormal
  }
  case game.can_invite(model), room.invited_member, room.invite {
    True, "", token if token != "" ->
      ui.action_form(game.Invite, [
        h.div([a.class("grid gap-3")], [
          member_field(model),
          ui.submit(
            "Invite member",
            ui.ColorTeal,
            case string.trim(model.username) {
              "" -> ui.ButtonStateDisabled
              _ -> state
            },
          ),
          ui.help_text(
            "Inviting a member pauses the player link until you withdraw the invitation.",
          ),
        ]),
      ])
    True, name, _ if name != "" ->
      h.div([a.class("grid gap-3")], [
        ui.help_text(
          "Seat reserved for " <> name <> ". They can accept on Games.",
        ),
        ui.button_on_click(
          "Withdraw invitation",
          ui.ColorNeutral,
          state,
          game.Withdraw,
        ),
      ])
    _, _, _ -> element.none()
  }
}

fn sign_in(model: game.Model) -> Element(game.Msg) {
  case model.auth {
    session.Unauthenticated ->
      ui.button_on_click(
        "Sign In",
        ui.ColorNeutral,
        ui.ButtonStateNormal,
        game.SignIn,
      )
    _ -> element.none()
  }
}

fn setup(model: game.Model) -> Element(game.Msg) {
  ui.card("setup", [
    h.section([a.class("grid gap-4")], case model.id, model.invited {
      "", _ -> [
        ui.flex_between(heading("Choose your side"), sound_button(model.sound)),
        h.div([a.class("grid gap-2")], [
          side_button("defenders", "Protect the king · First move", model),
          side_button("attackers", "Surround the king", model),
        ]),
        create_game(model),
        sign_in(model),
        notice(model),
      ]
      _, True -> [
        ui.flex_between(heading("Join the game"), sound_button(model.sound)),
        case game.allowed(model, "join") {
          True ->
            ui.help_text(case model.auth {
              session.Authenticated(_) ->
                "Join with your account. You can return from Games on any device."
              _ ->
                "Join as a guest in this browser or sign in first to play across devices."
            })
          False -> note("Your role cannot join games.")
        },
        ui.button_on_click(
          "Join game",
          ui.ColorTeal,
          case game.allowed(model, "join") {
            True -> ui.ButtonStateNormal
            False -> ui.ButtonStateDisabled
          },
          game.Join,
        ),
        sign_in(model),
      ]
      _, False -> [
        case model.notice {
          "" -> ui.loading("Opening game…", ui.ColorTeal)
          _ -> notice(model)
        },
        case model.notice {
          "" | "offline" -> element.none()
          _ -> sign_in(model)
        },
      ]
    }),
  ])
}

fn notice(model: game.Model) -> Element(msg) {
  case model.notice {
    "" -> element.none()
    "offline" ->
      ui.loading("Reconnecting… Checking the latest board.", ui.ColorOrange)
    reason -> ui.notice(reason, ui.ColorRed, False, None)
  }
}

fn outcome(frame: game.Frame) -> String {
  case frame.end {
    "escape" -> "Defenders win · King escaped"
    "enclosure" -> "Attackers win · King surrounded"
    "no_legal_moves" ->
      string.capitalise(frame.winner) <> " win · No moves left"
    "repetition" -> "Draw · Threefold repetition"
    _ -> string.capitalise(frame.turn) <> " to move"
  }
}

fn rematch(model: game.Model, room: game.Room) -> Element(game.Msg) {
  let state = case model.online, model.pending {
    False, _ -> ui.ButtonStateDisabled
    _, True -> ui.ButtonStatePending
    _, _ -> ui.ButtonStateNormal
  }
  let side = case room.role {
    "attackers" -> "Defenders"
    _ -> "Attackers"
  }
  let button = fn(label, action, color) {
    ui.button_on_click(label, color, state, game.Rematch(action))
  }
  h.div([a.class("grid gap-2")], case room.rematch {
    "sent" -> [
      note("Rematch offered. Waiting for your opponent…"),
      button("Cancel offer", "cancel", ui.ColorNeutral),
    ]
    "received" -> [
      note("Your opponent wants a rematch. You’ll play as " <> side <> "."),
      h.div([a.class("flex gap-2")], [
        button("Accept rematch", "accept", ui.ColorTeal),
        button("Decline", "decline", ui.ColorNeutral),
      ]),
    ]
    _ -> [
      case room.rematch {
        "declined" -> note("Your opponent declined the rematch.")
        _ ->
          note(
            "Swap sides and play again in this room. You’ll play as "
            <> side
            <> ".",
          )
      },
      button("Offer rematch", "offer", ui.ColorTeal),
    ]
  })
}

fn status(
  model: game.Model,
  room: game.Room,
  frame: game.Frame,
) -> Element(game.Msg) {
  let delivery = case model.cursor, game.archived(room) {
    None, False -> model.delivery
    _, _ -> game.NoDelivery
  }
  let title = case
    room.ready,
    model.cursor,
    frame.end,
    frame.turn == room.role
  {
    False, _, _, _ -> "Waiting for opponent"
    True, None, "", True -> "Your move"
    _, _, _, _ -> outcome(frame)
  }
  let subtitle = case game.archived(room), model.cursor {
    True, _ -> "Replay · Game " <> int.to_string(room.round)
    _, Some(index) -> {
      let behind = game.latest(room) - index
      "Reviewing · "
      <> int.to_string(behind)
      <> case behind {
        1 -> " move behind"
        _ -> " moves behind"
      }
    }
    False, None ->
      case room.role {
        "spectator" -> "Spectating"
        _ -> "Playing as " <> string.capitalise(room.role)
      }
  }
  let color = case model.cursor, room.role {
    _, _ if room.round != room.current_round -> ui.ColorOrange
    Some(_), _ -> ui.ColorOrange
    None, "attackers" -> ui.ColorPink
    None, "defenders" -> ui.ColorTeal
    _, _ -> ui.ColorNeutral
  }
  ui.card("status", [
    h.section([a.class("grid gap-3"), a.role("status")], [
      ui.flex_between(
        ui.status_badge(subtitle, color),
        sound_button(model.sound),
      ),
      case room.opponent {
        "" -> element.none()
        name -> ui.help_text("Playing against " <> name)
      },
      case delivery {
        game.Sending(move) -> heading(move.from <> " → " <> move.to)
        _ -> heading(title)
      },
      case delivery {
        game.NoDelivery -> element.none()
        game.Sending(_) ->
          h.p([a.class("text-sm text-orange-300")], [text("Sending move…")])
        game.Saved -> note("✓ Saved · Waiting for delivery")
        game.Delivered ->
          h.p(
            [
              a.class("text-sm text-teal-300"),
              a.title("Your opponent’s browser received the move."),
            ],
            [text("✓✓ Delivered to opponent")],
          )
      },
      case game.can_rematch(model, room) {
        True -> rematch(model, room)
        False -> element.none()
      },
      case frame.targets, frame.end, delivery {
        _, _, game.Sending(_) -> element.none()
        [_, ..], "", _ ->
          h.p([a.class("text-sm text-orange-300")], [
            text(
              case frame.targets {
                [_] -> "Raichi"
                _ -> "Tuichu"
              }
              <> " · Announced "
              <> string.join(frame.targets, ", "),
            ),
          ])
        _, _, _ -> element.none()
      },
      case
        room.ready,
        model.cursor,
        frame.end,
        frame.turn == room.role,
        delivery
      {
        True, None, "", True, game.NoDelivery ->
          note(case model.selected {
            "" -> "Select a piece to see its legal moves."
            square -> "Choose a destination for " <> square <> "."
          })
        False, _, _, _, _ if room.role == "spectator" ->
          note("Play begins when the second player joins.")
        False, _, _, _, _ ->
          case room.invite, room.invited_member, game.can_invite(model) {
            "", "", _ if room.invite_version > 0 ->
              ui.help_text(
                "Seat reserved. Sign in as the member who sent the invitation to change it.",
              )
            "", "", _ -> ui.help_text("Player invitations have been revoked.")
            _, "", False ->
              ui.help_text("Share the one-use player link with your opponent.")
            _, _, _ -> element.none()
          }
        _, _, _, _, _ -> element.none()
      },
      notice(model),
      invite_member(model, room),
      case room.invite {
        "" -> element.none()
        token -> share(model, "join", token, "Copy player invite", ui.ColorTeal)
      },
      case room.watch {
        "" -> element.none()
        token ->
          share(model, "watch", token, "Copy spectator link", ui.ColorNeutral)
      },
      case room.watch {
        "" -> element.none()
        token ->
          ui.disclosure(
            "Show private links",
            ui.Plain("hf-links text-sm text-zinc-400"),
            model.links_open,
            game.ToggleLinks,
            [
              case room.invite {
                "" -> element.none()
                invite -> link_field("Player invite", "join", invite)
              },
              link_field("Spectator link", "watch", token),
            ],
          )
      },
    ]),
  ])
}

fn link_field(title: String, kind: String, token: String) -> Element(msg) {
  h.label([], [
    text(title),
    h.input([a.attribute("readonly", ""), a.value(game.link(kind, token))]),
  ])
}

fn share(
  model: game.Model,
  kind: String,
  token: String,
  title: String,
  color: ui.Color,
) -> Element(game.Msg) {
  let #(label, variant) = case model.copied == kind {
    True -> #("Link copied ✓", ui.ColorGreen)
    False -> #(title, color)
  }
  ui.button_on_click(
    label,
    variant,
    ui.ButtonStateNormal,
    game.Copy(kind, token),
  )
}

fn step(
  title: String,
  path: String,
  index: Int,
  disabled: Bool,
) -> Element(game.Msg) {
  h.button(
    [
      a.type_("button"),
      a.disabled(disabled),
      a.title(title),
      a.attribute("aria-label", title),
      event.on_click(game.Seek(index)),
    ],
    [
      h.svg(
        [
          a.attribute("viewBox", "0 0 24 24"),
          a.attribute("stroke", "currentColor"),
          a.attribute("stroke-width", "2"),
          a.attribute("fill", "none"),
        ],
        [svg.path([a.attribute("d", path)])],
      ),
    ],
  )
}

fn entry(frame: game.Frame, i: Int, cursor: Int) -> Element(game.Msg) {
  h.li([], [
    h.button(
      [
        a.type_("button"),
        event.on_click(game.Seek(i)),
        a.attribute("aria-current", case i == cursor {
          True -> "step"
          False -> "false"
        }),
      ],
      [
        h.span([], [text(int.to_string(i))]),
        case i {
          0 -> text("Starting position")
          _ ->
            h.span([a.class("hf-notation")], [
              board.piece(board.piece_at(frame.board, frame.to)),
              text(frame.from <> " → " <> frame.to),
            ])
        },
        h.small([], [
          text(case frame.end, frame.warning, frame.captures {
            "", "", [] -> ""
            "", warning, _ if warning != "" -> warning
            "", "", cs -> "× " <> string.join(cs, ", ")
            _, _, _ -> "End"
          }),
        ]),
      ],
    ),
  ])
}

fn round_picker(model: game.Model, room: game.Room) -> Element(game.Msg) {
  case room.current_round {
    1 -> element.none()
    _ -> {
      let options =
        list.range(room.current_round, 1)
        |> list.map(fn(number) {
          let suffix = case number == room.current_round {
            True -> " · Current"
            False -> " · Replay"
          }
          let value = int.to_string(number)
          #(value, "Game " <> value <> suffix)
        })
      ui.compact_select(
        "Game in this room",
        options,
        int.to_string(game.selected_round(model, room)),
        fn(v) {
          game.ChooseRound(int.parse(v) |> result.unwrap(room.current_round))
        },
      )
    }
  }
}

fn timeline(model: game.Model, room: game.Room) -> Element(game.Msg) {
  let cursor = game.position(model, room)
  let latest = game.latest(room)
  ui.card("timeline", [
    h.section([a.class("grid gap-3")], [
      round_picker(model, room),
      ui.flex_between(
        heading(
          "Move " <> int.to_string(cursor) <> " of " <> int.to_string(latest),
        ),
        case game.archived(room), model.cursor {
          True, _ -> ui.link_primary("Go to live game", game.Live)
          False, None -> ui.status_badge("Latest", ui.ColorTeal)
          False, Some(_) -> ui.link_primary("Go to latest", game.Live)
        },
      ),
      h.input([
        a.class("w-full accent-teal-400 cursor-pointer disabled:cursor-default"),
        a.type_("range"),
        a.min("0"),
        a.max(int.to_string(latest)),
        a.value(int.to_string(cursor)),
        a.disabled(latest == 0),
        a.attribute("aria-label", "Review move"),
        event.on_input(fn(v) {
          game.Seek(int.parse(v) |> result.unwrap(cursor))
        }),
      ]),
      h.div([a.class("hf-steps")], [
        step("Starting position", "M6 5v14M18 5l-7 7 7 7", 0, cursor == 0),
        step("Previous move", "M15 5l-7 7 7 7", cursor - 1, cursor == 0),
        step("Next move", "M9 5l7 7-7 7", cursor + 1, cursor == latest),
        step("Latest move", "M18 5v14M6 5l7 7-7 7", latest, cursor == latest),
      ]),
      h.ol(
        [a.class("hf-log"), a.attribute("aria-label", "Move history")],
        room.history
          |> list.index_map(fn(f, i) { entry(f, i, cursor) })
          |> list.reverse(),
      ),
    ]),
  ])
}

fn instructions(model: game.Model) -> Element(game.Msg) {
  ui.disclosure(
    "How to play",
    ui.Plain("hf-rules text-sm leading-relaxed space-y-3 text-zinc-400"),
    model.rules_open,
    game.ToggleRules,
    [
      h.p([], [
        text(
          "The eight teal defenders move first. Help the crowned king reach an edge outside a camp. The sixteen pink attackers win by surrounding the king on all four sides.",
        ),
      ]),
      h.p([], [
        text(
          "Slide any piece horizontally or vertically across empty squares. No jumping. Only the king may leave the throne. Nobody may enter or cross it. Attackers can move within their own camp or leave it, but cannot re-enter.",
        ),
      ]),
      h.p([], [
        text(
          "Capture an enemy by finishing a move that traps it between two of your pieces. The king helps capture. Empty camps and the throne count as blockers only when surrounding the king.",
        ),
      ]),
      h.p([], [
        text(
          "After each defender move, open escape routes are announced automatically. Raichi means one route and Tuichu means two or more. On the next defender turn, the king can escape only along an announced route that is still clear.",
        ),
      ]),
      h.p([], [
        text(
          "A player with no legal moves loses. The third occurrence of a position with the same turn and announced targets is a draw.",
        ),
      ]),
    ],
  )
}

/// Render the creation screen, invitation or private room.
pub fn view(
  model: game.Model,
  map: fn(game.Msg) -> msg,
  chat: Element(msg),
) -> Element(msg) {
  case game.can_open(model) {
    True -> room_view(model, map, chat)
    False ->
      ui.error_state(
        ui.ErrorPermission,
        "Game access unavailable",
        "Your role does not allow this game view.",
        None,
      )
  }
}

fn room_view(
  model: game.Model,
  map: fn(game.Msg) -> msg,
  chat: Element(msg),
) -> Element(msg) {
  let setup_first = case model.room {
    None -> True
    Some(room) -> !room.ready && room.role != "spectator"
  }
  let #(surface, panel) = case model.room {
    None -> #(board.preview(), [element.map(setup(model), map)])
    Some(room) -> {
      let frame = game.frame_at(room, game.position(model, room))
      #(board.view(model, frame), [
        element.map(status(model, room, frame), map),
        chat,
        case room.current_round == 1 && game.latest(room) == 0 {
          True -> element.none()
          False -> element.map(timeline(model, room), map)
        },
      ])
    }
  }
  h.div([], [
    ui.flex_between(
      h.div([], [
        h.a([a.href("/games"), a.class("hf-link text-sm")], [text("‹ Games")]),
        ui.page_title("Hnefatafl", "hnefatafl-title"),
      ]),
      case model.id {
        "" ->
          h.p([a.class("italic font-light text-zinc-400 text-sm sm:text-lg")], [
            text("Viking chess · 9 × 9"),
          ])
        id ->
          h.div([a.class("flex flex-col items-end gap-2")], [
            ui.status_badge("Room " <> id, ui.ColorNeutral),
            h.a([a.href("/games/hnefatafl"), a.class("hf-link text-sm")], [
              text("New game"),
            ]),
          ])
      },
    ),
    h.div([a.class("hf-play")], [
      element.map(surface, map),
      h.aside(
        [
          a.classes([
            #("min-w-0", True),
            #("max-[821px]:order-first", setup_first),
          ]),
        ],
        list.append(panel, [element.map(instructions(model), map)]),
      ),
    ]),
  ])
}
