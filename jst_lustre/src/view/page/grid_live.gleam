//// Live and turn-based Grid share placement, inspection and board controls.

import games/grid
import games/grid/power
import games/grid_live.{type Model, type Msg, Action} as live
import gleam/dict
import gleam/int
import gleam/list
import lustre/attribute as a
import lustre/element.{type Element}
import lustre/element/html.{text} as h
import routes
import view/page/grid.{energy} as board
import view/ui

fn num(i: Int) {
  int.to_string(i)
}

fn team(id: Int) {
  case id {
    0 -> "Teal"
    _ -> "Pink"
  }
}

fn color(id: Int) {
  case id {
    1 -> ui.ColorPink
    _ -> ui.ColorTeal
  }
}

fn button(label: String, tone: ui.Color, msg: Msg) {
  ui.button_on_click(label, tone, ui.ButtonStateNormal, msg)
}

fn heading(title: String) {
  h.h2([a.class("text-xl font-semibold")], [text(title)])
}

fn setup(m: Model) {
  let #(title, tip, actions) = case m.phase, m.invite {
    live.Opening, _ -> #("Connecting…", "Opening the match.", [
      button("Cancel", ui.ColorNeutral, live.Exit),
    ])
    _, "join" -> #(
      "Private match",
      "You’ll play Pink. Join to start the match.",
      [
        button("Join match", ui.ColorPink, live.Start("join")),
        button("Back", ui.ColorNeutral, live.Exit),
      ],
    )
    _, "watch" -> #("Watch Grid", "Follow the live match as a spectator.", [
      button("Watch match", ui.ColorTeal, live.Start("watch")),
      button("Back", ui.ColorNeutral, live.Exit),
    ])
    _, _ -> #(
      "Defend your core",
      "Tap a junction to build a shooter or shield. Bring the enemy core to zero health to win.",
      [
        button("Play computer", ui.ColorTeal, live.Start("solo")),
        button("Invite a friend", ui.ColorPink, live.Start("host")),
        ui.quiet_action("Local turns", "Local turns", live.LocalGame),
      ],
    )
  }
  h.div([], [
    ui.context_heading(
      "Games",
      routes.Games,
      "Grid",
      "grid-title",
      ui.status_badge("Real time", ui.ColorTeal),
    ),
    h.div([a.class("game-play")], [
      h.div([a.class("min-w-0")], [element.map(board.feature().preview, Action)]),
      h.aside([a.class("space-y-5")], [
        ui.panel_card("grid-setup", [
          h.div([a.class("space-y-4")], [
            heading(title),
            ui.help_text(tip),
            case m.notice {
              "" -> element.none()
              note -> h.p([a.class("text-orange-300 text-sm")], [text(note)])
            },
            h.div([a.class("grid gap-3")], actions),
          ]),
        ]),
        ui.help_text(
          "Both sides play at once. Allow about 8 minutes. No account needed.",
        ),
        instructions(m),
      ]),
    ]),
  ])
}

fn instructions(m: Model) {
  ui.disclosure(
    "How to play",
    ui.Plain("game-rules"),
    m.game.rules_open,
    Action(grid.ToggleRules),
    [
      h.div(
        [a.class("mt-3 space-y-3 text-sm text-zinc-300 leading-relaxed")],
        list.map(
          [
            "Drag to build. Each junction costs 10 dots plus 1 per 10 units of conduit. Retrace a line to double its slots. The line closes during work.",
            "Your core makes 40 dots every 5 seconds. 10 dots = 1 energy. Lines show dots / slots. Crossings consume 1 energy and 1 slot each.",
            "Construction, active shooters and shields share power. Extra energy fills junctions. Their numbers and gold rings show charge out of 2.",
            "Shooters cost 3. Each shot costs 1 and hits the nearest enemy in the orange lane ahead.",
            "Shields cost 2. A wall spends 1 to stop 3 enemy power across all crossing lines or 1.25 per shot. Aim at the generator to bypass its wall.",
            "Each core upgrade consumes one cycle of output, starting at 40 dots. Each level needs another connected junction. Stored charge keeps devices working.",
            "Five hits capture a junction and cut its lines. Cores have 60 HP. Simultaneous core losses are a draw.",
          ],
          fn(t) { h.p([], [text(t)]) },
        ),
      ),
    ],
  )
}

fn team_status(m: Model, id: Int) {
  let b = m.game.plan.board
  let core = grid.node(b, id)
  let hp = grid.health(b, id)
  let title = case m.phase == live.Live && m.frame.computer && id == 1 {
    True -> "CPU"
    False -> team(id)
  }
  let power = case grid.offline(m.game, core.owner) {
    True -> "Ⅱ"
    False -> num(core.level * 4)
  }
  let tone = case id {
    0 -> "text-teal-300"
    _ -> "text-pink-400"
  }
  h.div([a.class("min-w-0 flex-1 space-y-0.5 " <> tone)], [
    h.div(
      [
        a.class(
          "flex justify-between items-center text-xs sm:text-sm font-semibold",
        ),
      ],
      [
        text(title <> " " <> num(hp)),
        h.span([a.class("font-mono text-zinc-300")], [text(power <> " ⚡")]),
      ],
    ),
    h.div(
      [
        a.class("flex gap-0.5"),
        a.role("meter"),
        a.attribute("aria-label", team(id) <> " core health"),
        a.attribute("aria-valuemax", num(grid.core_hp)),
        a.attribute("aria-valuemin", "0"),
        a.attribute("aria-valuenow", num(hp)),
        a.title(num(hp) <> " of " <> num(grid.core_hp) <> " HP"),
      ],
      [
        h.span([a.class("h-1.5 w-full bg-zinc-700")], [
          h.span(
            [
              a.class("block h-full bg-current"),
              a.style([#("width", num(hp * 100 / grid.core_hp) <> "%")]),
            ],
            [],
          ),
        ]),
      ],
    ),
  ])
}

fn score(m: Model) {
  let role = case m.phase, m.role {
    live.Local, _ ->
      case grid.active(m.game) {
        grid.Teal -> "Teal’s turn"
        grid.Pink -> "Pink’s turn"
      }
    _, 2 -> "Spectating"
    _, _ -> "You play " <> team(m.role)
  }
  h.div([a.class("grid-score")], [
    team_status(m, 0),
    h.div([a.class("px-1 text-center leading-none")], [
      case m.phase {
        live.Local ->
          h.div([a.class("font-mono text-base font-semibold tabular-nums")], [
            text("Turn " <> num(m.game.turn)),
          ])
        _ ->
          h.div([a.class("text-[11px] font-mono text-zinc-300")], [
            text("⚡ / 5s"),
          ])
      },
      h.span([a.class("text-[11px] text-zinc-300")], [text(role)]),
    ]),
    team_status(m, 1),
    ui.quiet_action("Menu", "Match menu", Action(grid.ToggleMenu)),
  ])
}

fn action_for(m: Model) {
  let g = m.game
  let b = g.plan.board
  case g.selected {
    grid.Clash(i) ->
      case list.first(list.drop(g.plan.supply.crossings, i)) {
        Ok(c) -> {
          let l = grid.crossing_line(c, grid.active(g))
          let label = case grid.paused(b, l) {
            True -> "Switch on"
            False -> "Switch off"
          }
          ui.quiet_action(label, label, Action(grid.ToggleLine(l.a, l.b)))
        }
        Error(_) -> element.none()
      }
    grid.Linking(_) | grid.Aim(_) ->
      ui.quiet_action("Cancel", "Cancel placement", Action(grid.Cancel))
    grid.Focus(id) ->
      case dict.has_key(b.devices, id) && grid.online(g, id) {
        True -> ui.quiet_action("Connect", "Connect", Action(grid.BeginLink))
        False -> element.none()
      }
    _ -> element.none()
  }
}

fn console_text(m: Model) {
  let g = m.game
  let bill = live.value(m.frame.upgrade_left, m.role)
  case m.phase, g.selected {
    live.Live, _ if !m.online -> "Reconnecting…"
    live.Live, _ if m.role == 2 -> "Spectating · Core power per 5s"
    live.Live, _ if bill > 0 ->
      "Core offline · "
      <> num(grid.dots(bill))
      <> " dots left\nDevices run on stored energy"
    _, _ if m.notice != "" -> m.notice
    _, _ if g.feedback != "" -> g.feedback
    live.Local, grid.Idle -> {
      let left = power.unspent(g.plan.net)
      let total = grid.output(g, grid.active(g))
      let reserves =
        dict.fold(g.start.charge, 0, fn(sum, id, v) {
          case grid.node(g.start, id).owner == grid.active(g) {
            True -> sum + v - grid.stored(g, id)
            False -> sum
          }
        })
      case total, reserves {
        0, _ -> "0 this turn"
        _, v if v > 0 -> "Stored · " <> energy(v) <> " used"
        _, _ -> energy(left) <> " / " <> energy(total)
      }
    }
    _, _ -> board.hint(g)
  }
}

fn console_bar(m: Model) {
  let g = m.game
  h.div([a.class("grid-console")], [
    element.map(board.tray(g), Action),
    h.div(
      [
        a.class(
          "flex-1 min-w-0 text-xs leading-[14px] sm:text-sm whitespace-pre-line text-zinc-200",
        ),
      ],
      [text(console_text(m))],
    ),
    action_for(m),
    case m.phase {
      live.Local ->
        h.div([a.class("flex items-center gap-1.5")], [
          ui.quiet_action("Undo", "Undo", Action(grid.Undo)),
          button(
            "End turn",
            case grid.active(g) {
              grid.Teal -> ui.ColorTeal
              grid.Pink -> ui.ColorPink
            },
            Action(grid.EndTurn),
          ),
        ])
      _ -> element.none()
    },
  ])
}

fn sheet(title: String, contents: List(Element(Msg)), close: Element(Msg)) {
  h.div([a.class("grid-sheet")], [
    h.div([a.class("w-full max-w-sm px-4 space-y-2")], [
      ui.flex_between(heading(title), close),
      ..contents
    ]),
  ])
}

fn help(m: Model) {
  let legend = case m.phase {
    live.Local -> "Lines show flow / capacity per turn."
    _ -> "Lines show moving dots / slots. Long trips tie up slots."
  }
  sheet(
    "How to play",
    [
      ui.help_text(
        "Drag to build. 10 dots = 1 energy. "
        <> legend
        <> " Retrace to double slots. The line closes during work.",
      ),
      ui.help_text(
        "Shooters cost 3 and fire forward for 1 per shot. Shields cost 2. Their walls spend 1 to stop 3 enemy power or 1.25 to block a shot. Hit the generator directly.",
      ),
      ui.help_text(
        "Upgrades use power. A core spends its full output for one cycle. Devices can use stored charge.",
      ),
      ui.help_text(
        "5 hits take a junction. 60 destroy a core. Crossings cost 1 power and 1 lane each.",
      ),
    ],
    ui.close_button("Close rules", Action(grid.ToggleRules)),
  )
}

fn menu(m: Model) {
  let close = ui.close_button("Close menu", Action(grid.ToggleMenu))
  let local = m.phase == live.Local
  case m.game.confirming, m.game.rules_open {
    True, _ ->
      sheet(
        case local {
          True -> "Restart Grid?"
          False -> "Resign this match?"
        },
        [
          button(
            "Keep playing",
            ui.ColorNeutral,
            Action(grid.ConfirmRestart(False)),
          ),
          case local {
            True -> button("Restart", ui.ColorRed, Action(grid.Restart))
            False -> button("Resign", ui.ColorRed, live.Resign)
          },
        ],
        close,
      )
    _, True -> help(m)
    _, _ ->
      sheet(
        "Grid",
        [
          case m.watch != "" {
            True ->
              ui.copy_field(
                "Spectator link",
                m.watch,
                m.copied == m.watch,
                live.Copy(m.watch),
              )
            False -> element.none()
          },
          button("How to play", ui.ColorNeutral, Action(grid.ToggleRules)),
          ui.menu_link("‹ Games", ui.ColorNeutral, routes.Games),
          case local, m.role == 2 {
            True, _ ->
              button(
                "Restart game",
                ui.ColorNeutral,
                Action(grid.ConfirmRestart(True)),
              )
            _, False ->
              button(
                "Resign match",
                ui.ColorRed,
                Action(grid.ConfirmRestart(True)),
              )
            _, _ -> element.none()
          },
          case local || m.role == 2 {
            True -> button("Back to setup", ui.ColorNeutral, live.Exit)
            False -> element.none()
          },
        ],
        close,
      )
  }
}

fn overlay(m: Model) {
  let f = m.frame
  let local = m.phase == live.Local
  let winner = case local && grid.won(m.game.start) {
    True ->
      case grid.active(m.game) {
        grid.Teal -> 0
        grid.Pink -> 1
      }
    False -> f.winner
  }
  let setup = button("Back to setup", ui.ColorNeutral, live.Exit)
  case winner, f.ready || local, m.game.menu_open {
    w, _, _ if w >= 0 ->
      sheet(
        case w {
          2 -> "Draw"
          _ -> team(w) <> " wins"
        },
        [
          case local, f.requested, m.role {
            True, _, _ ->
              button("Play again", ui.ColorTeal, Action(grid.Restart))
            _, _, 2 -> element.none()
            _, True, _ -> ui.help_text("Waiting for the other player.")
            _, _, _ -> button("Play again", color(m.role), live.PlayAgain)
          },
          setup,
        ],
        element.none(),
      )
    _, False, _ ->
      sheet(
        "Waiting for a player",
        [
          ui.help_text("The match starts when both players join."),
          case m.role {
            0 ->
              h.div([a.class("space-y-2")], [
                ui.copy_field(
                  "Player link",
                  m.join,
                  m.copied == m.join,
                  live.Copy(m.join),
                ),
                ui.copy_field(
                  "Spectator link",
                  m.watch,
                  m.copied == m.watch,
                  live.Copy(m.watch),
                ),
              ])
            _ -> element.none()
          },
          setup,
        ],
        element.none(),
      )
    _, _, True -> menu(m)
    _, _, _ -> element.none()
  }
}

fn running(m: Model) {
  let g = m.game
  let modal =
    g.menu_open
    || grid.won(g.start)
    || { m.phase == live.Live && { !m.frame.ready || m.frame.winner >= 0 } }
  h.div([a.class("grid-stage")], [
    h.div(
      [
        a.class("grid-arena"),
        a.id("grid-arena"),
        case modal {
          True -> a.attribute("inert", "")
          False -> a.none()
        },
      ],
      [score(m), element.map(board.field(g, False), Action), console_bar(m)],
    ),
    overlay(m),
  ])
}

/// The same full-screen board and gestures serve both match modes.
pub fn view(m: Model) -> Element(Msg) {
  case m.phase {
    live.Local | live.Live -> running(m)
    _ -> setup(m)
  }
}
