//// Private game lobby, live board, and read-only timeline.

import games/board
import games/hnefatafl as game
import games/lobby
import gleam/int
import gleam/list
import gleam/option.{type Option, None, Some}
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
  case games.rows {
    None ->
      case games.error {
        "" -> ui.loading("Loading your games…", ui.ColorTeal)
        _ -> element.none()
      }
    Some([]) ->
      ui.help_text(case game.allowed(model, "create") {
        True ->
          "No games or invitations yet. Start a game and choose a member or share a private link."
        False -> "No games or invitations yet."
      })
    Some(rows) -> {
      let #(invites, joined) =
        list.partition(rows, fn(row) { row.status == "invitation" })
      let #(now, later) =
        list.partition(joined, fn(row) {
          row.status == "turn" || row.status == "rematch"
        })
      h.div([], [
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
    case model.auth, lobby.can_list(model.auth) {
      session.Pending, _ -> element.none()
      session.Unauthenticated, _ ->
        h.div([a.class("flex flex-wrap gap-3 justify-between items-center")], [
          ui.help_text(
            "Play as a guest in this browser. Sign in for member invitations and games across devices.",
          ),
          ui.button_on_click(
            "Sign In",
            ui.ColorTeal,
            ui.ButtonStateNormal,
            sign_in,
          ),
        ])
      _, False -> ui.help_text("Your role does not allow access to games.")
      _, True ->
        element.fragment([
          case games.error {
            "" -> element.none()
            reason -> ui.notice(reason, ui.ColorOrange, False, None)
          },
          element.map(directory(model, games), wrap),
        ])
    },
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

fn member_field(model: game.Model) -> Element(game.Msg) {
  let options = case model.members {
    game.Available(members) ->
      list.map(members, fn(m) { #(m.username, m.username) })
    _ -> []
  }
  h.div([a.class("grid gap-2 min-w-0")], [
    case model.room {
      None ->
        ui.form_select(
          "Opponent",
          "game-member",
          "username",
          [#("", "Share a player link"), #("@jst", "Challenge jst"), ..options],
          model.username,
          game.Username,
          [a.disabled(model.pending || model.inviting)],
        )
      Some(_) ->
        ui.compact_form_select(
          "Opponent",
          [#("", "Share a player link"), ..options],
          model.username,
          game.Username,
          [
            a.id("game-member"),
            a.name("username"),
            a.disabled(model.pending || model.inviting || options == []),
          ],
        )
    },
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
  ui.action_form(game.Create, [
    h.div([a.class("grid gap-3")], [
      member_field(model),
      ui.submit(
        case model.pending, string.trim(model.username) {
          True, _ -> "Creating…"
          False, "@jst" -> "Send challenge"
          False, "" -> "Create private game"
          False, _ -> "Create and invite"
        },
        ui.ColorTeal,
        case model.pending {
          True -> ui.ButtonStatePending
          False -> ui.ButtonStateNormal
        },
      ),
      ui.help_text(case model.username, model.auth {
        "@jst", _ ->
          "Notify the jst topic. The first signed-in player to accept takes the seat."
        "", session.Unauthenticated ->
          "Anyone with your player link can join. Save the game URL to return in this browser."
        "", _ ->
          "Share the player link after creating the game. Your opponent can play as a guest."
        _, _ -> "Only the selected member can take the seat."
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
  case room.challenge, room.invite {
    True, token if token != "" ->
      h.div([a.class("grid gap-2")], [
        case model.unconfirmed {
          True ->
            ui.notice(
              "The challenge notification could not be confirmed. Share the link instead.",
              ui.ColorOrange,
              False,
              None,
            )
          False -> ui.help_text("Waiting for a signed-in player to accept.")
        },
        share(model, "challenge", token, "Copy challenge link", ui.ColorTeal),
      ])
    _, _ -> invite_or_share(model, room, state)
  }
}

fn invite_or_share(
  model: game.Model,
  room: game.Room,
  state: ui.ButtonState,
) -> Element(game.Msg) {
  case game.can_invite(model), room.invited_member, room.invite {
    True, "", token if token != "" ->
      h.div([a.class("grid gap-2")], [
        member_field(model),
        case model.username {
          "" -> share(model, "join", token, "Copy player invite", ui.ColorTeal)
          _ ->
            ui.button_on_click(
              "Invite member",
              ui.ColorTeal,
              state,
              game.Invite,
            )
        },
      ])
    False, "", token if token != "" ->
      share(model, "join", token, "Copy player invite", ui.ColorTeal)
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
        ui.flex_between(
          heading("Choose your side"),
          ui.sound_toggle("Game sound", model.sound, game.ToggleSound),
        ),
        h.div([a.class("grid gap-2")], [
          side_button("defenders", "Protect the king · First move", model),
          side_button("attackers", "Surround the king", model),
        ]),
        create_game(model),
        notice(model),
      ]
      _, True -> [
        ui.flex_between(
          heading("Join the game"),
          ui.sound_toggle("Game sound", model.sound, game.ToggleSound),
        ),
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

fn side_icon(side: String) -> Element(msg) {
  case side {
    "defenders" -> board.piece("D")
    _ -> board.piece("A")
  }
}

// A fixed first seat keeps the opponent's icon and name anchored across turns.
fn players(room: game.Room, frame: game.Frame) -> Element(msg) {
  let spectator = room.role == "spectator"
  let side = case spectator {
    True -> "defenders"
    False -> room.role
  }
  let other = case side {
    "defenders" -> "attackers"
    _ -> "defenders"
  }
  let first = case spectator {
    True -> "Defenders"
    False -> "You"
  }
  let second = case spectator, room.ready, room.opponent {
    True, _, _ -> "Attackers"
    _, False, _ -> "Waiting…"
    _, _, "" -> "Opponent"
    _, _, name -> name
  }
  let seat = fn(role, name) {
    let active = room.ready && frame.turn == role
    let description =
      name
      <> " · "
      <> string.capitalise(role)
      <> case active {
        True -> " to move"
        False -> ""
      }
    ui.participant(side_icon(role), name, description, active)
  }
  h.div(
    [
      a.class(
        "grid min-w-0 items-center gap-1 "
        <> case spectator {
          True -> "grid-cols-2"
          False -> "grid-cols-[3.875rem_minmax(0,1fr)]"
        },
      ),
    ],
    [seat(side, first), seat(other, second)],
  )
}

fn rematch(model: game.Model, room: game.Room) -> Element(game.Msg) {
  let state = case model.online, model.pending {
    False, _ -> ui.ButtonStateDisabled
    _, True -> ui.ButtonStatePending
    _, _ -> ui.ButtonStateNormal
  }
  let action = fn(label, description, kind, color) {
    ui.compact_action(label, description, color, state, game.Rematch(kind))
  }
  case room.rematch {
    "sent" -> action("Cancel offer", "Cancel offer", "cancel", ui.ColorNeutral)
    "received" ->
      h.div([a.class("grid grid-cols-2 gap-1")], [
        action("Yes", "Accept rematch", "accept", ui.ColorTeal),
        action("No", "Decline", "decline", ui.ColorNeutral),
      ])
    _ -> action("Rematch", "Offer rematch", "offer", ui.ColorTeal)
  }
}

fn result_row(
  model: game.Model,
  room: game.Room,
  frame: game.Frame,
) -> Element(game.Msg) {
  let label = case room.rematch, frame.end, frame.winner == room.role {
    "received", _, _ -> "Rematch?"
    "declined", _, _ -> "Declined"
    "sent", _, _ -> "Offered"
    _, "repetition", _ -> "Draw"
    _, _, True -> "You won"
    _, _, False -> "You lost"
  }
  case game.can_rematch(model, room) {
    True ->
      h.div([a.class("flex items-center justify-between gap-1")], [
        h.strong(
          [a.class("min-w-0 truncate text-xs"), a.title(outcome(frame))],
          [text(label)],
        ),
        h.div([a.class("grid w-[6.25rem] shrink-0")], [rematch(model, room)]),
      ])
    False ->
      h.span(
        [
          a.class("block truncate text-sm font-semibold"),
          a.title(outcome(frame)),
        ],
        [text(outcome(frame))],
      )
  }
}

// Announce moves even when another panel is open. The visible row stays one line.
fn turn_description(
  model: game.Model,
  room: game.Room,
  frame: game.Frame,
) -> String {
  case model.notice, room.ready, model.cursor, frame.end, model.delivery {
    "offline", _, _, _, _ -> "Reconnecting… Checking the latest board."
    notice, _, _, _, _ if notice != "" -> notice
    _, False, _, _, _ -> "Waiting for opponent"
    _, _, Some(_), _, _ -> "Reviewing · " <> outcome(frame)
    _, _, _, _, _ if room.round != room.current_round ->
      "Replay · " <> outcome(frame)
    _, _, _, end, _ if end != "" -> outcome(frame)
    _, _, _, _, game.Sending(move) ->
      "Sending " <> move.from <> " → " <> move.to
    _, _, _, _, _ if frame.targets != [] ->
      frame.warning
      <> " · "
      <> string.join(frame.targets, ", ")
      <> " · "
      <> outcome(frame)
    _, _, _, _, _ if room.role == "spectator" ->
      "Spectating · " <> outcome(frame)
    _, _, _, _, _ if frame.turn == room.role -> "Your move"
    _, _, _, _, _ -> outcome(frame)
  }
}

fn status(
  model: game.Model,
  room: game.Room,
  frame: game.Frame,
) -> Element(game.Msg) {
  let description = turn_description(model, room, frame)
  let summary = case model.notice, game.archived(room), model.cursor {
    reason, _, _ if reason != "" ->
      h.span(
        [
          a.class(
            "block text-xs leading-4 text-orange-300 max-h-10 overflow-y-auto [overflow-wrap:anywhere]",
          ),
        ],
        [text(description)],
      )
    _, True, _ | _, _, Some(_) ->
      ui.quiet_action(
        case game.archived(room) {
          True -> "Replay " <> int.to_string(room.round) <> " · Go live"
          False -> "Reviewing · Go to latest"
        },
        case game.archived(room) {
          True -> "Go to live game"
          False -> "Go to latest"
        },
        game.Live,
      )
    _, _, _ if frame.end != "" -> result_row(model, room, frame)
    _, _, _ -> players(room, frame)
  }
  h.section(
    [a.class("grid w-full grid-cols-[minmax(0,1fr)_auto_2.75rem] items-center")],
    [
      h.div([a.class("min-w-0")], [
        h.span([a.role("status"), a.class("sr-only")], [text(description)]),
        summary,
      ]),
      case room.watch {
        "" -> h.span([], [])
        token ->
          ui.disclosure(
            "Share",
            ui.Popover("game-share", "Share game links"),
            model.links_open,
            game.ShowLinks(!model.links_open),
            [
              case room.invite {
                "" -> element.none()
                invite ->
                  link_field(
                    model,
                    "Player invite",
                    case room.challenge {
                      True -> "challenge"
                      False -> "join"
                    },
                    invite,
                  )
              },
              link_field(model, "Spectator link", "watch", token),
            ],
          )
      },
      ui.sound_toggle("Game sound", model.sound, game.ToggleSound),
    ],
  )
}

// The log has no moves until the second seat is filled.
fn waiting(model: game.Model, room: game.Room) -> Element(game.Msg) {
  h.section([a.class("grid grid-cols-1 gap-3 [overflow-wrap:anywhere]")], [
    heading("Waiting for opponent"),
    case room.invite, room.invited_member {
      _, _ if room.role == "spectator" ->
        note("Play begins when the second player joins.")
      "", "" if room.invite_version > 0 ->
        ui.help_text(
          "Seat reserved. Sign in as the member who sent the invitation to change it.",
        )
      "", "" -> ui.help_text("Player invitations have been revoked.")
      _, _ -> invite_member(model, room)
    },
  ])
}

fn link_field(
  model: game.Model,
  title: String,
  kind: String,
  token: String,
) -> Element(game.Msg) {
  ui.copy_field(
    title,
    game.link(kind, token),
    model.copied == kind,
    game.Copy(kind, token),
  )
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

fn receipt(delivery: game.Delivery) -> Element(msg) {
  let #(mark, description) = case delivery {
    game.Saved -> #("✓", "Saved · Waiting for delivery")
    game.Delivered -> #("✓✓", "Delivered to opponent")
    _ -> #("", "")
  }
  h.span([a.class("text-xs text-teal-300"), a.title(description)], [
    h.span([a.attribute("aria-hidden", "true")], [text(mark)]),
    h.span([a.class("sr-only")], [text(description)]),
  ])
}

fn entry(
  frame: game.Frame,
  i: Int,
  cursor: Int,
  delivery: game.Delivery,
) -> Element(game.Msg) {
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
              receipt(delivery),
            ])
        },
        h.small([a.class("min-w-0 text-right [overflow-wrap:anywhere]")], [
          text(case frame.captures {
            [] -> ""
            squares -> "× " <> string.join(squares, ", ")
          }),
          case frame.end, frame.warning {
            "", "" -> element.none()
            "", warning ->
              h.span([a.class("block text-orange-300")], [
                text(warning <> " · " <> string.join(frame.targets, ", ")),
              ])
            _, _ -> h.span([a.class("block")], [text(outcome(frame))])
          },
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
            True -> " · Live"
            False -> ""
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
  case room.ready {
    False if model.links_open -> element.none()
    False -> waiting(model, room)
    True ->
      h.section([a.class("flex flex-col gap-2 min-h-0 flex-1")], [
        h.div([a.class("grid grid-cols-2 gap-1 items-center h-9 shrink-0")], [
          h.span([a.class("truncate text-sm font-semibold tabular-nums")], [
            text(case latest {
              0 -> "Starting position"
              _ ->
                "Move "
                <> int.to_string(cursor)
                <> " of "
                <> int.to_string(latest)
            }),
          ]),
          round_picker(model, room),
        ]),
        ..case latest {
          0 -> []
          _ -> [
            h.input([
              a.class("w-full shrink-0 accent-teal-400 cursor-pointer"),
              a.type_("range"),
              a.min("0"),
              a.max(int.to_string(latest)),
              a.value(int.to_string(cursor)),
              a.attribute("aria-label", "Review move"),
              event.on_input(fn(v) {
                game.Seek(int.parse(v) |> result.unwrap(cursor))
              }),
            ]),
            h.div([a.class("hf-steps shrink-0")], [
              step("Starting position", "M6 5v14M18 5l-7 7 7 7", 0, cursor == 0),
              step("Previous move", "M15 5l-7 7 7 7", cursor - 1, cursor == 0),
              step("Next move", "M9 5l7 7-7 7", cursor + 1, cursor == latest),
              step(
                "Latest move",
                "M18 5v14M6 5l7 7-7 7",
                latest,
                cursor == latest,
              ),
            ]),
            h.ol(
              [
                a.class("hf-log flex-1 min-h-[4.5rem]"),
                a.attribute("aria-label", "Move history"),
              ],
              room.history
                |> list.index_map(fn(f, i) {
                  let delivery = case i == latest && !game.archived(room) {
                    True -> model.delivery
                    False -> game.NoDelivery
                  }
                  entry(f, i, cursor, delivery)
                })
                |> list.reverse(),
            ),
          ]
        }
      ])
  }
}

fn rule_piece(piece: String, description: String) -> Element(msg) {
  h.div([a.class("flex items-start gap-1")], [
    h.span([a.class("w-8 shrink-0")], [board.piece(piece)]),
    h.p([], [text(description)]),
  ])
}

fn instructions() -> Element(msg) {
  h.div([a.class("text-sm leading-relaxed space-y-3 text-zinc-300 pr-1")], [
    rule_piece(
      "D",
      "The eight defenders move first. Protect the king and clear an escape route.",
    ),
    rule_piece(
      "K",
      "The king wins by escaping to an edge outside a camp after announcing the route.",
    ),
    rule_piece(
      "A",
      "The sixteen attackers win by surrounding the king on all four sides.",
    ),
    h.p([], [
      text(
        "The highlighted player moves next. Select a piece to see its legal moves, then choose a destination.",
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
        "A player with no legal moves loses. The third occurrence of a position with the same turn and announced targets is a draw. A rematch swaps sides.",
      ),
    ]),
  ])
}

fn panel(
  model: game.Model,
  room: game.Room,
  map: fn(game.Msg) -> msg,
  chat: Option(Element(msg)),
  unread: Int,
) -> Element(msg) {
  let frame = game.frame_at(room, game.position(model, room))
  let rules = ui.Tab(game.Rules, "Rules", 0, instructions())
  let rest = case chat {
    None -> [rules]
    Some(thread) -> [ui.Tab(game.RoomChat, "Chat", unread, thread), rules]
  }
  ui.tabbed_panel(
    "game",
    "Game panels",
    element.map(status(model, room, frame), map),
    [
      ui.Tab(
        game.GameLog,
        "Game log",
        0,
        element.map(timeline(model, room), map),
      ),
      ..rest
    ],
    model.panel,
    fn(tab) { map(game.SelectPanel(tab)) },
  )
}

/// Render the creation screen, invitation or private room.
pub fn view(
  model: game.Model,
  map: fn(game.Msg) -> msg,
  chat: Option(Element(msg)),
  unread: Int,
) -> Element(msg) {
  case model.id, model.auth, game.can_open(model), game.can_host(model) {
    _, session.Unauthenticated, _, _ if model.invited && model.challenge_link ->
      ui.sign_in_required("accept this Hnefatafl challenge", map(game.SignIn))
    _, _, False, _ ->
      ui.error_state(
        ui.ErrorPermission,
        "Game access unavailable",
        "Your role does not allow this game view.",
        None,
      )
    "", _, _, False ->
      ui.error_state(
        ui.ErrorPermission,
        "Game creation unavailable",
        "Your role cannot create games.",
        None,
      )
    _, _, _, _ -> room_view(model, map, chat, unread)
  }
}

fn room_view(
  model: game.Model,
  map: fn(game.Msg) -> msg,
  chat: Option(Element(msg)),
  unread: Int,
) -> Element(msg) {
  let #(surface, sidebar) = case model.room {
    None -> #(
      board.preview(),
      h.aside(
        [
          a.class(case model.id, model.invited, model.notice {
            id, False, "" if id != "" -> "min-w-0"
            _, _, _ -> "min-w-0 max-[821px]:order-first"
          }),
        ],
        [
          element.map(setup(model), map),
          ui.disclosure(
            "How to play",
            ui.Plain("hf-rules"),
            model.rules_open,
            map(game.ToggleRules),
            [instructions()],
          ),
        ],
      ),
    )
    Some(room) -> #(
      board.view(model, game.frame_at(room, game.position(model, room))),
      h.aside([a.class("min-w-0 relative self-stretch")], [
        h.div(
          [
            a.class(
              "h-[clamp(27rem,67dvh,35rem)] min-[821px]:absolute min-[821px]:inset-0 min-[821px]:h-auto",
            ),
          ],
          [panel(model, room, map, chat, unread)],
        ),
      ]),
    )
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
            case game.can_invite(model) {
              True ->
                h.a([a.href("/games/hnefatafl"), a.class("hf-link text-sm")], [
                  text("New game"),
                ])
              False -> element.none()
            },
          ])
      },
    ),
    h.div([a.class("hf-play")], [element.map(surface, map), sidebar]),
  ])
}
