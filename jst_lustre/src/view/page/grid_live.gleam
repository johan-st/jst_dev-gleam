//// Live and turn-based Grid share placement, inspection and board controls.

import games/grid
import games/grid/power
import games/grid_live.{type Model, type Msg, Action} as live
import gleam/dict
import gleam/int
import gleam/list
import gleam/option.{Some}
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
      "Drag from your core, then choose a device while the junction builds. Destroy the enemy core to win.",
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
            "Pull a node from your core or any powered site. A junction costs 10 dots plus 1 per 10 units of conduit. 10 dots make 1 energy.",
            "Your core starts at 4 energy every 8 seconds. Numbers show available power. An accumulator costs 2, stores spare energy and shows its charge in gold.",
            "Tap a node or conduit to upgrade. You can stop at any point and keep your progress. The site goes offline and shares power with other work. Upgrading a core takes all its production.",
            "Equal gains cost twice as much every +4 output or storage, +40 range or shield reach, or +2 conduit slots. The first +4 output costs 6 energy, then 12, then 24.",
            "Boost stops automatically once core output grows by 4 or conduit capacity doubles. You can stop early and keep every gain.",
            "Lines show moving dots and capacity. Fractions speed up travel. Retrace to upgrade. Crossings cancel 1 energy and 1 slot on each line.",
            "A shooter costs 3. It turns to the nearest enemy in any direction. Tap it, then an enemy to lock on. Tap the target again for auto. Each 45° costs a dot. The orange arc tracks work toward a 1-energy shot.",
            "A shield costs 2. Its wall stops 3 hostile dots per dot or a shot for 1.25 energy. Shoot the emitter directly to bypass its wall.",
            "Convert for the new device price. Destroy removes a friendly node and its lines. Five hits remove a basic junction and its lines. Cores are unarmed and have 60 HP.",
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
    True -> "↑" <> energy(grid.production(core.invest))
    False -> energy(grid.production(core.invest))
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
            text("⚡ / " <> num(grid.cycle_seconds(m.game)) <> "s"),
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
    grid.Focus(id) -> {
      let own =
        grid.node(b, id).owner == grid.active(g)
        && !grid.core(id)
        && { m.phase == live.Local || m.role != 2 }
      case own, g.panel, grid.online(g, id), dict.get(b.devices, id) {
        False, _, _, _ | _, grid.ConfirmDestroy, _, _ -> element.none()
        _, _, False, _ ->
          case grid.upgrading(b, id, id) {
            True -> element.none()
            False ->
              ui.quiet_action(
                "Destroy",
                "Destroy",
                Action(grid.Show(grid.ConfirmDestroy)),
              )
          }
        _, grid.Default, _, Error(_) | _, grid.Default, _, Ok(grid.Shooter) ->
          ui.quiet_action(
            "Actions",
            "Node actions",
            Action(grid.Show(grid.Actions)),
          )
        _, grid.Convert, _, _ ->
          ui.quiet_action("Back", "Back", Action(grid.Show(grid.Actions)))
        _, _, _, Ok(_) ->
          ui.quiet_action("Connect", "Connect", Action(grid.BeginLink))
        _, _, _, _ -> element.none()
      }
    }
    _ -> element.none()
  }
}

fn console_text(m: Model) {
  let g = m.game
  case m.phase, g.selected {
    live.Live, _ if !m.online -> "Reconnecting…"
    live.Live, _ if m.role == 2 ->
      "Spectating · Core power per " <> num(grid.cycle_seconds(g)) <> "s"
    _, _ if m.notice != "" -> m.notice
    _, _ if g.feedback != "" -> g.feedback
    live.Local, grid.Idle -> {
      let left = power.unspent(g.plan.net)
      let total = grid.output(g, grid.active(g))
      let reserves =
        dict.fold(g.plan.board.charge, 0, fn(sum, id, v) {
          case grid.node(g.plan.board, id).owner == grid.active(g) {
            True -> sum + v - grid.stored(g, id)
            False -> sum
          }
        })
      case total, reserves {
        _, v if v > 0 -> "Stored · " <> energy(v) <> " used"
        0, _ -> "Core offline · Tap ↑ to stop"
        _, _ -> energy(left) <> " / " <> energy(total)
      }
    }
    _, _ -> board.hint(g)
  }
}

fn console_bar(m: Model) {
  let g = m.game
  h.div(
    [
      a.classes([
        #("grid-console", True),
        #("grid-local", m.phase == live.Local),
      ]),
    ],
    [
      element.map(board.tray(g), Action),
      ..case board.quick_fit(g), m.online {
        Some(options), True -> [element.map(options, Action)]
        _, _ -> [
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
        ]
      }
    ],
  )
}

fn sheet(title: String, contents: List(Element(Msg)), close: Element(Msg)) {
  h.div(
    [
      a.class("grid-sheet overflow-y-auto overscroll-contain"),
      a.style([#("align-content", "safe center")]),
    ],
    [
      h.div([a.class("w-full max-w-sm px-4 space-y-2")], [
        ui.flex_between(heading(title), close),
        ..contents
      ]),
    ],
  )
}

fn help(m: Model) {
  let legend = case m.phase {
    live.Local -> "Lines show flow and capacity per turn."
    _ ->
      "Choose a device while building. Lines show dots and capacity. Boost stops at +4 output or double capacity."
  }
  sheet(
    "How to play",
    [
      ui.help_text(
        "Drag to build. 10 dots = 1 energy. "
        <> legend
        <> " Only accumulators store power. They cost 2 and show a gold ring.",
      ),
      ui.help_text(
        "Retrace a line or tap Upgrade. The site goes offline until stopped. The price doubles every +4 output or storage, +40 range or shield reach, or +2 slots.",
      ),
      ui.help_text(
        "Shooter · 3. Turns cost 1 dot per 45°. The orange arc tracks the next 1-energy shot. Tap a shooter, then an enemy to lock on. Tap again for auto.",
      ),
      ui.help_text(
        "Shield · 2. Stop 3 dots per dot or block a shot for 1.25 energy. Hit the emitter directly. Five hits remove a basic junction and its lines. Cores have 60 HP.",
      ),
      ui.help_text(
        "Tap a node or its Actions button to upgrade, convert or destroy. Conversions cost the new device price.",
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
