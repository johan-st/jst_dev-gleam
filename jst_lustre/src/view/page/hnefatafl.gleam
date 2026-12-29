//// Private game lobby, live board, and read-only timeline.

import games/board
import games/hnefatafl as game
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

fn resume(model: game.Model) -> Element(msg) {
  case model.last_room {
    "" -> element.none()
    id ->
      h.a([a.class("hf-link text-sm"), a.href("/games/hnefatafl/" <> id)], [
        text("Return to room " <> id <> " →"),
      ])
  }
}

/// Games is accessible to guests in the main navigation.
pub fn games(model: game.Model) -> Element(game.Msg) {
  h.div([], [
    ui.page_header("Games", Some("Play a friend in a private room.")),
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
          h.span([a.class("hf-link inline-block")], [text("Play Hnefatafl →")]),
        ]),
        h.div([a.class("hf-mini"), a.attribute("aria-hidden", "true")], [
          board.preview(),
        ]),
      ]),
    ]),
    resume(model),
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

fn setup(model: game.Model) -> Element(game.Msg) {
  ui.card("setup", [
    h.section([a.class("grid gap-4")], case model.id, model.invited {
      "", _ -> [
        ui.flex_between(heading("Choose your side"), sound_button(model.sound)),
        h.div([a.class("grid gap-2")], [
          side_button("defenders", "Protect the king · First move", model),
          side_button("attackers", "Surround the king", model),
        ]),
        ui.button_on_click(
          case model.pending {
            True -> "Creating…"
            False -> "Create private game"
          },
          ui.ColorTeal,
          case model.pending, game.allowed(model, "create") {
            True, _ -> ui.ButtonStatePending
            _, False -> ui.ButtonStateDisabled
            False, True -> ui.ButtonStateNormal
          },
          game.Create,
        ),
        case game.allowed(model, "create") {
          True -> note("Share the invitation with a friend. No account needed.")
          False -> note("Your role cannot create games.")
        },
        resume(model),
        notice(model),
      ]
      _, True -> [
        ui.flex_between(heading("Join the game"), sound_button(model.sound)),
        case game.allowed(model, "join") {
          True ->
            note(
              "Claim the open seat in this browser. You can return here to finish the game later.",
            )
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
      ]
      _, False -> [
        case model.notice {
          "" -> ui.loading("Opening game…", ui.ColorTeal)
          _ -> notice(model)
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
          note("Send the one-use invitation to your opponent.")
        _, _, _, _, _ -> element.none()
      },
      notice(model),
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
pub fn view(model: game.Model) -> Element(game.Msg) {
  case game.can_open(model) {
    True -> room_view(model)
    False ->
      ui.error_state(
        ui.ErrorPermission,
        "Game access unavailable",
        "Your role does not allow this game view.",
        None,
      )
  }
}

fn room_view(model: game.Model) -> Element(game.Msg) {
  let #(surface, panel) = case model.room {
    None -> #(board.preview(), [setup(model)])
    Some(room) -> {
      let frame = game.frame_at(room, game.position(model, room))
      #(board.view(model, frame), [
        status(model, room, frame),
        timeline(model, room),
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
      surface,
      h.aside([a.class("min-w-0")], list.append(panel, [instructions(model)])),
    ]),
  ])
}
