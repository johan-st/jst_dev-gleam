//// Private game lobby, live board, and read-only timeline.

import games/board
import games/computer as bot
import games/hnefatafl as game
import games/lobby
import gleam/dict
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
import routes
import session
import view/page/computer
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
  pending: Option(lobby.Pending),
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
      <> " · "
      <> case row.branch {
        0 -> "Game " <> int.to_string(row.round)
        _ -> bot.label(row.round, row.branch)
      }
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
              let state = fn(accept) {
                case pending {
                  None -> ui.ButtonStateNormal
                  Some(p)
                    if p.id == row.id
                    && accept == { p.stage != lobby.Declining }
                  -> ui.ButtonStatePending
                  _ -> ui.ButtonStateDisabled
                }
              }
              [
                ui.button_on_click(
                  "Accept",
                  ui.ColorTeal,
                  state(True),
                  lobby.Reply(row, True),
                ),
                ui.button_on_click(
                  "Decline",
                  ui.ColorNeutral,
                  state(False),
                  lobby.Reply(row, False),
                ),
              ]
            }
          }
        _ -> [
          ui.status_badge(status, color),
          ui.button_link(
            label,
            routes.GameRoom(row.id, routes.GameLog, routes.latest),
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
          "No games or invitations yet. Play against the computer, invite a member or share a private link."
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
            "Sign in",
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
    h.a([a.href(routes.to_string(routes.Hnefatafl)), a.class("hf-feature")], [
      h.div([a.class("space-y-4")], [
        h.div([], [
          h.h2([a.class("text-2xl font-semibold")], [text("Hnefatafl")]),
          h.p([a.class("font-light italic text-zinc-400")], [
            text("Viking chess"),
          ]),
        ]),
        h.div([a.class("flex gap-2")], [
          ui.status_badge("1–2 players", ui.ColorTeal),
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
  ui.icon_choice(
    side_icon(side),
    string.capitalise(side),
    desc,
    model.side == side,
    model.pending,
    case side {
      "defenders" -> ui.ColorTeal
      _ -> ui.ColorPink
    },
    game.PickSide(side),
  )
}

fn opponent_field(model: game.Model) -> Element(game.Msg) {
  let options = case model.members {
    game.Available(members) ->
      list.map(members, fn(m) {
        let label = case string.lowercase(m.username) {
          "computer" -> m.username <> " (member)"
          _ -> m.username
        }
        #("member/" <> m.username, label)
      })
    _ -> []
  }
  let selected = case model.opponent {
    game.PlayerLink -> ""
    game.Computer -> "computer"
    game.Challenge -> "@jst"
    game.InviteMember(name) -> "member/" <> name
  }
  let pick = fn(value) {
    game.PickOpponent(case value {
      "computer" -> game.Computer
      "@jst" -> game.Challenge
      "member/" <> name -> game.InviteMember(name)
      _ -> game.PlayerLink
    })
  }
  h.div([a.class("grid gap-2 min-w-0")], [
    case model.room {
      None -> {
        let choices = [#("@jst", "Open challenge"), ..options]
        let choices = case game.can_choose(model, game.Computer) {
          True -> [#("computer", "Computer"), ..choices]
          False -> choices
        }
        ui.form_select(
          "Opponent",
          "game-member",
          "username",
          [#("", "Share a player link"), ..choices],
          selected,
          pick,
          [a.disabled(model.pending || model.inviting)],
        )
      }
      Some(_) ->
        ui.compact_form_select(
          "Opponent",
          [#("", "Share a player link"), ..options],
          selected,
          pick,
          [
            a.id("game-member"),
            a.name("username"),
            a.disabled(model.pending || model.inviting || options == []),
          ],
        )
    },
    case model.members {
      game.Available([]) if model.id != "" ->
        ui.help_text("No opponents are listed. Share a player link instead.")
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
      opponent_field(model),
      case model.opponent {
        game.Computer -> computer.setup(model)
        _ -> element.none()
      },
      ui.submit(
        case model.pending, model.opponent {
          True, _ -> "Creating…"
          False, game.PlayerLink -> "Create private game"
          False, game.Computer -> "Play against computer"
          False, game.Challenge -> "Send challenge"
          False, game.InviteMember(_) -> "Create and invite"
        },
        ui.ColorTeal,
        case model.pending, model.opponent, bot.encode(model.draft) {
          True, _, _ -> ui.ButtonStatePending
          _, game.Computer, Error(_) -> ui.ButtonStateDisabled
          _, _, _ -> ui.ButtonStateNormal
        },
      ),
      ui.help_text(case model.opponent, model.auth {
        game.Challenge, _ ->
          "I’ll get a push notification with a challenge link. The first signed-in player to accept gets the seat."
        game.Computer, _ ->
          "The computer plays the other side. Defenders move first."
        game.PlayerLink, session.Unauthenticated ->
          "Anyone with your player link can join. Save the game URL to return in this browser."
        game.PlayerLink, _ ->
          "Share the player link after creating the game. Your opponent can play as a guest."
        game.InviteMember(_), _ -> "Only the selected member can take the seat."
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
        opponent_field(model),
        case model.opponent {
          game.InviteMember(_) ->
            ui.button_on_click(
              "Invite member",
              ui.ColorTeal,
              state,
              game.Invite,
            )
          _ -> share(model, "join", token, "Copy player link", ui.ColorTeal)
        },
      ])
    False, "", token if token != "" ->
      share(model, "join", token, "Copy player link", ui.ColorTeal)
    can_invite, name, _ if name != "" ->
      h.div([a.class("grid gap-3")], [
        ui.help_text(
          "Seat reserved for " <> name <> ". They can accept on Games.",
        ),
        case can_invite {
          True ->
            ui.button_on_click(
              "Withdraw invitation",
              ui.ColorNeutral,
              state,
              game.Withdraw,
            )
          False -> element.none()
        },
      ])
    _, _, _ -> element.none()
  }
}

fn sign_in(model: game.Model) -> Element(game.Msg) {
  case model.auth {
    session.Unauthenticated ->
      ui.button_on_click(
        "Sign in",
        ui.ColorNeutral,
        ui.ButtonStateNormal,
        game.SignIn,
      )
    _ -> element.none()
  }
}

fn setup(model: game.Model) -> Element(game.Msg) {
  ui.panel_card("setup", [
    h.section([a.class("grid gap-4")], case model.id, model.invited {
      "", _ -> [
        ui.flex_between(
          heading("Choose your side"),
          ui.sound_toggle("Game sound", model.sound, game.ToggleSound),
        ),
        h.div([a.class("grid auto-rows-fr gap-2")], [
          side_button("defenders", "Guard the king · Go first", model),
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
                "To play across devices, sign in before joining. Playing as a guest? Bookmark the board once it opens and come back in this browser."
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
          "offline" | "session busy" | "Could not read the game." ->
            ui.button_on_click(
              "Try again",
              ui.ColorTeal,
              ui.ButtonStateNormal,
              game.RetryConnection,
            )
          "This game is private." <> _ -> sign_in(model)
          _ -> element.none()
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
    "session busy" ->
      ui.notice(
        "Another tab is setting up your session. Close it if this continues. We’ll keep trying.",
        ui.ColorOrange,
        False,
        None,
      )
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

const thinking = "is thinking…"

fn computer_turn(room: game.Room, frame: game.Frame) -> Bool {
  room.computer && room.role != "spectator" && frame.turn != room.role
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
    _, False, _ if room.invited_member != "" -> room.invited_member
    _, False, _ if room.invite_version > 0 -> "Reserved"
    _, False, _ if room.invite == "" -> "Closed"
    _, False, _ -> "Open seat"
    _, _, "" -> "Guest"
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
    let activity = case active && computer_turn(room, frame) {
      True -> Some(thinking)
      False -> None
    }
    ui.participant(side_icon(role), name, description, active, activity)
  }
  h.div(
    [
      a.class(
        "grid min-w-0 items-center gap-1 "
        <> case spectator {
          True -> "grid-cols-2"
          False ->
            "grid-cols-[3.875rem_minmax(0,1fr)] max-[360px]:grid-cols-[3.5rem_minmax(0,1fr)]"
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
  let turn = case computer_turn(room, frame) {
    True -> "Computer " <> thinking
    False -> outcome(frame)
  }
  case model.notice, room.ready, model.cursor, frame.end, model.delivery {
    "offline", _, _, _, _ -> "Reconnecting… Checking the latest board."
    "session busy", _, _, _, _ ->
      "Waiting for another tab to finish session setup…"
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
      <> turn
    _, _, _, _, _ if room.role == "spectator" ->
      "Spectating · " <> outcome(frame)
    _, _, _, _, _ if frame.turn == room.role -> "Your move"
    _, _, _, _, _ -> turn
  }
}

fn status(
  model: game.Model,
  room: game.Room,
  frame: game.Frame,
) -> Element(game.Msg) {
  let description = turn_description(model, room, frame)
  let switching = !game.replay_ready(model, room)
  let summary = case model.notice, game.archived(room), model.cursor {
    reason, _, _ if reason != "" && { room.ready || reason == "offline" } ->
      h.span(
        [
          a.class(
            "block text-xs leading-4 text-orange-300 max-h-10 overflow-y-auto [overflow-wrap:anywhere]",
          ),
        ],
        [text(description)],
      )
    _, _, _ if switching -> {
      let number = game.selected_round(model, room)
      let label = case room.computer {
        True -> {
          let line = game.line(room, number)
          bot.label(line.number, line.branch)
        }
        False -> "game " <> int.to_string(number)
      }
      ui.loading("Loading " <> label <> "…", ui.ColorNeutral)
    }
    _, True, _ | _, _, Some(_) ->
      ui.quiet_action(
        case game.archived(room) {
          True ->
            case room.computer {
              True -> "Replay · Back to current"
              False ->
                "Replay "
                <> int.to_string(room.round)
                <> " · Back to "
                <> int.to_string(room.current_round)
            }
          False -> "Reviewing · Go to latest"
        },
        case game.archived(room) {
          True -> "Back to current game"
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
                    case room.challenge {
                      True -> "Challenge link"
                      False -> "Player link"
                    },
                    case room.challenge {
                      True -> "challenge"
                      False -> "join"
                    },
                    invite,
                  )
              },
              link_field(model, "Spectator link", "watch", token),
              ui.help_text(
                "Spectators can watch and join the chat. They can see recent messages from earlier rounds too.",
              ),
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
    heading(case room.role, room.invite, room.invite_version {
      "spectator", _, _ -> "Waiting for opponent"
      _, "", 0 -> "Invitations closed"
      _, _, _ -> "Waiting for opponent"
    }),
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
    case model.notice {
      "" | "offline" -> element.none()
      _ -> notice(model)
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

fn search_result(report: bot.Report, current: Bool) -> Element(msg) {
  h.span(
    [
      a.class(
        "col-start-2 col-end-4 grid gap-0.5 pt-1 text-xs tabular-nums text-zinc-400",
      ),
    ],
    [
      text(bot.summary(report)),
      case current || report.stop == "cap" {
        True ->
          h.span(
            [
              a.class(case report.stop {
                "cap" -> "text-orange-300"
                _ -> "text-zinc-400"
              }),
            ],
            [text(bot.detail(report))],
          )
        False -> element.none()
      },
      case current {
        True ->
          h.span([], [
            text(
              "Seed "
              <> report.settings.seed
              <> " · "
              <> bot.difficulty(report.settings),
            ),
          ])
        False -> element.none()
      },
    ],
  )
}

fn entry(
  room: game.Room,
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
        case dict.get(room.reports, i) {
          Ok(report) -> search_result(report, i == cursor)
          Error(_) -> element.none()
        },
      ],
    ),
  ])
}

fn round_picker(model: game.Model, room: game.Room) -> Element(game.Msg) {
  case room.current_round {
    _ if room.computer -> {
      let options =
        room.lines
        |> list.index_map(fn(line, i) {
          let suffix = case i + 1 == room.current_round {
            True -> " · Current"
            False -> ""
          }
          #(int.to_string(i + 1), bot.label(line.number, line.branch) <> suffix)
        })
        |> list.reverse
      ui.compact_form_select(
        "Round in this room",
        options,
        int.to_string(game.selected_round(model, room)),
        fn(v) {
          game.ChooseRound(int.parse(v) |> result.unwrap(room.current_round))
        },
        [
          a.disabled(
            model.changing != None || model.pending || room.current_round == 1,
          ),
        ],
      )
    }
    1 -> element.none()
    _ -> {
      let options =
        list.range(room.current_round, 1)
        |> list.map(fn(number) {
          let value = int.to_string(number)
          let label = case number == room.current_round {
            True -> "Current · " <> value
            False -> "Game " <> value
          }
          #(value, label)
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

fn computer_round(
  model: game.Model,
  room: game.Room,
  index: Int,
) -> Element(game.Msg) {
  let line = game.line(room, room.round)
  let open = game.frame_at(room, index).end == ""
  let enabled = game.controls(model, room)
  let dirty = bot.changed(model.draft, room.settings)
  let state = case model.changing {
    Some(game.Fork) -> ui.ButtonStatePending
    Some(_) -> ui.ButtonStateDisabled
    _ if !open || !model.online || model.pending || dirty ->
      ui.ButtonStateDisabled
    _ -> ui.ButtonStateNormal
  }
  h.div([a.class("grid gap-1 shrink-0")], [
    h.div(
      [
        a.class(
          "flex gap-2 items-center max-[360px]:grid max-[360px]:grid-cols-1",
        ),
      ],
      [
        round_picker(model, room),
        case enabled && open {
          True ->
            h.div([a.class("grid shrink-0")], [
              ui.compact_action(
                "Branch from here",
                "Branch from here",
                ui.ColorTeal,
                state,
                game.SubmitComputer(game.Fork),
              ),
            ])
          False -> element.none()
        },
      ],
    ),
    case line.parent {
      0 -> element.none()
      id -> {
        let parent = game.line(room, id)
        h.p([a.class("text-xs text-teal-300")], [
          text(
            "From "
            <> bot.label(parent.number, parent.branch)
            <> " · Move "
            <> int.to_string(line.ply),
          ),
        ])
      }
    },
    case enabled, open, dirty {
      True, False, _ -> ui.help_text("Review an earlier move to branch.")
      True, True, True ->
        ui.help_text("Apply or discard your Computer changes before branching.")
      _, _, _ -> element.none()
    },
  ])
}

fn timeline(model: game.Model, room: game.Room) -> Element(game.Msg) {
  let cursor = game.position(model, room)
  let latest = game.latest(room)
  case room.ready {
    False if model.links_open -> element.none()
    False -> waiting(model, room)
    True ->
      h.section([a.class("flex flex-col gap-2 min-h-0 flex-1")], [
        case room.computer {
          True -> computer_round(model, room, cursor)
          False -> element.none()
        },
        h.div(
          [
            a.class(case room.computer {
              True -> "flex justify-between gap-1 items-center shrink-0"
              False -> "grid grid-cols-2 gap-1 items-center h-9 shrink-0"
            }),
          ],
          [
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
            case room.computer {
              True -> element.none()
              False -> round_picker(model, room)
            },
          ],
        ),
        h.fieldset(
          [
            a.class("contents"),
            a.attribute("aria-label", "Replay moves"),
            a.disabled(
              !game.replay_ready(model, room)
              || model.changing == Some(game.Fork),
            ),
          ],
          case latest {
            0 -> [
              ui.help_text(case room.role, game.frame_at(room, 0).turn {
                "spectator", _ -> "Defenders move first."
                side, turn if side == turn ->
                  case game.can_play(model, room) {
                    True ->
                      case model.selected {
                        "" -> "Select a piece to see its legal moves."
                        _ -> "Choose a highlighted destination."
                      }
                    False -> "Defenders move first."
                  }
                _, _ -> "Waiting for the defenders’ first move."
              }),
            ]
            _ -> [
              h.input([
                a.class(
                  "w-full shrink-0 accent-teal-400 cursor-pointer disabled:cursor-not-allowed disabled:opacity-40",
                ),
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
                step(
                  "Starting position",
                  "M6 5v14M18 5l-7 7 7 7",
                  0,
                  cursor == 0,
                ),
                step("Previous move", "M15 5l-7 7 7 7", cursor - 1, cursor == 0),
                step("Next move", "M9 5l7 7-7 7", cursor + 1, cursor == latest),
                step(
                  "Latest move",
                  "M18 5v14M6 5l7 7-7 7",
                  latest,
                  model.cursor == None
                    && { game.archived(room) || model.replay == routes.latest },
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
                    entry(room, f, i, cursor, delivery)
                  })
                  |> list.reverse(),
              ),
            ]
          },
        ),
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
  tab: routes.GameTab,
  room: game.Room,
  map: fn(game.Msg) -> msg,
  chat: Option(Element(msg)),
  unread: Int,
) -> Element(msg) {
  let frame = game.frame_at(room, game.position(model, room))
  let route = fn(panel) { routes.GameRoom(model.id, panel, model.replay) }
  let chat_tab = case tab {
    routes.RoomChat(_) -> tab
    _ -> routes.RoomChat(None)
  }
  let controls = game.controls(model, room)
  let selected = case tab, chat {
    routes.Computer, _ if !controls -> routes.GameLog
    routes.RoomChat(_), None -> routes.GameLog
    _, _ -> tab
  }
  let rules = ui.Tab(route(routes.Rules), "Rules", 0, instructions())
  let rest = case chat {
    None -> [rules]
    Some(thread) -> [ui.Tab(route(chat_tab), "Chat", unread, thread), rules]
  }
  let rest = case controls {
    True -> [
      ui.Tab(
        route(routes.Computer),
        "Computer",
        0,
        element.map(computer.panel(model, room), map),
      ),
      ..rest
    ]
    False -> rest
  }
  ui.tabbed_panel(
    "game",
    "Game panels",
    element.map(
      h.div([a.class("w-full min-w-0")], [
        status(model, room, frame),
        case dict.get(room.reports, game.position(model, room)) {
          Ok(report) if report.stop == "cap" ->
            h.p([a.role("alert"), a.class("text-xs text-orange-300 pb-1")], [
              text(case report.depth {
                0 -> "5 s limit reached before a full search pass."
                depth ->
                  "5 s limit reached. Used depth "
                  <> int.to_string(depth)
                  <> "."
              }),
            ])
          _ -> element.none()
        },
      ]),
      map,
    ),
    [
      ui.Tab(
        route(routes.GameLog),
        "Game log",
        0,
        element.map(timeline(model, room), map),
      ),
      ..rest
    ],
    route(selected),
  )
}

/// Render the creation screen, invitation or private room.
pub fn view(
  model: game.Model,
  tab: routes.GameTab,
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
    _, _, _, _ -> room_view(model, tab, map, chat, unread)
  }
}

fn room_view(
  model: game.Model,
  tab: routes.GameTab,
  map: fn(game.Msg) -> msg,
  chat: Option(Element(msg)),
  unread: Int,
) -> Element(msg) {
  let #(surface, sidebar) = case model.room {
    None -> #(
      board.preview(),
      h.aside(
        [
          a.class(case model.id {
            "" -> "min-w-0 max-[820px]:order-first"
            _ -> "min-w-0"
          }),
        ],
        [
          element.map(setup(model), map),
          ui.disclosure(
            "How to play",
            ui.Plain("hf-rules mt-4"),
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
          [panel(model, tab, room, map, chat, unread)],
        ),
      ]),
    )
  }
  h.div([], [
    ui.context_heading(
      "Games",
      routes.Games,
      "Hnefatafl",
      "hnefatafl-title",
      case model.id {
        "" ->
          h.p([a.class("italic font-light text-zinc-400 text-sm sm:text-lg")], [
            text("Viking chess · 9 × 9"),
          ])
        id ->
          case game.valid_room(id) {
            True -> ui.status_badge("Room " <> id, ui.ColorNeutral)
            False -> element.none()
          }
      },
    ),
    h.div([a.class("hf-play")], [element.map(surface, map), sidebar]),
  ])
}
