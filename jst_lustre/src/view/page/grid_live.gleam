//// Live and turn-based Grid share placement, inspection and board controls.

import games/grid
import games/grid/power
import games/grid_live.{type Model, type Msg, Action} as live
import gleam/dict
import gleam/int
import gleam/list
import gleam/option.{None, Some}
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
      "Drag from your core to build a node. Hold the node and slide onto Attack, Shield or Storage. Destroy the enemy core to win.",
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
            "Your core supplies 4 energy every 8 seconds. Numbers on nodes show available power. A gold ring shows stored energy.",
            "Every junction starts at zero. Hold still, slide onto a field, then keep holding to spend incoming power. Lift to stop. Paid dots finish their trip. You can grow all three capabilities on the same node.",
            "Tap to inspect. The buttons below the map queue a fixed spend of 3 energy on attack or 2 on shield or storage. Stop early to keep partial work.",
            "Hold a conduit to widen it or your core to raise output. They pause while upgrading. Boost restarts them automatically. Equal gains cost twice as much every +4 output or storage, +40 attack or shield reach, or +2 slots.",
            "Attack uses 1 energy per shot and a dot per 45° turn. Aim locks a target. Shields shrink under fire. A dot of shield charge intercepts 3 enemy dots. Hits consume up to 1.25 shield energy. Empty shields block nothing.",
            "Storage fills from spare power. Crossing conduits lose 1 slot and 1 energy each. Five hits remove a junction and its lines. Cores have 60 HP.",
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

fn tool(
  label: String,
  hint: String,
  tone: ui.Color,
  enabled: Bool,
  msg: grid.Msg,
) {
  ui.radial_action(label, hint, element.none(), tone, enabled, Action(msg))
}

fn actions(m: Model) -> List(Element(Msg)) {
  let g = m.game
  let b = g.plan.board
  let own = grid.active(g)
  let cancel = tool("Back", "", ui.ColorNeutral, True, grid.Show(grid.Default))
  let link = tool("Link", "", ui.ColorNeutral, True, grid.BeginLink)
  let destroy =
    tool("Destroy", "", ui.ColorRed, True, grid.Show(grid.ConfirmDestroy))
  let back = tool("Cancel", "", ui.ColorNeutral, True, grid.Cancel)
  case g.selected {
    _ if m.phase == live.Live && { m.role == 2 || !m.online } -> []
    grid.Focus(id) -> {
      let n = grid.node(b, id)
      let busy = grid.upgrading(b, id, id)
      case n.owner == own, grid.core(id), g.panel {
        False, _, _ -> []
        _, _, grid.ConfirmDestroy -> [
          tool("Destroy now", "", ui.ColorRed, True, grid.Destroy),
          cancel,
        ]
        _, _, grid.Targeting -> [cancel]
        _, True, _ if busy -> [
          tool(
            "Stop",
            "upgrade",
            ui.ColorOrange,
            True,
            grid.CheckUpgrade(False),
          ),
        ]
        _, True, _ ->
          case m.phase {
            live.Live -> [
              tool(
                "Upgrade",
                "Output",
                ui.ColorOrange,
                True,
                grid.CheckUpgrade(True),
              ),
              tool("Boost", "+4", ui.ColorTeal, True, grid.Boost),
              link,
            ]
            _ -> [
              tool(
                "Upgrade",
                "Output",
                ui.ColorOrange,
                True,
                grid.CheckUpgrade(True),
              ),
              link,
            ]
          }
        _, False, _ ->
          case dict.has_key(b.tech.funding, id), busy {
            _, True -> []
            True, _ -> [
              tool("Stop", "funding", ui.ColorOrange, True, grid.StopFunding),
              destroy,
            ]
            False, _ -> {
              let enabled =
                m.phase == live.Live
                || { grid.online(g, id) && grid.build_power(g, id) > 0 }
              [
                tool(
                  "Attack",
                  "3 ⚡",
                  ui.ColorOrange,
                  enabled,
                  grid.Install(grid.Shooter),
                ),
                tool(
                  "Shield",
                  "2 ⚡",
                  ui.ColorTeal,
                  enabled,
                  grid.Install(grid.Shield),
                ),
                tool(
                  "Store",
                  "2 ⚡",
                  ui.ColorNeutral,
                  enabled,
                  grid.Install(grid.Accumulator),
                ),
                tool(
                  "Aim",
                  "",
                  ui.ColorOrange,
                  grid.reach(b, id) > 0,
                  grid.Show(grid.Targeting),
                ),
                tool(
                  "Link",
                  "",
                  ui.ColorNeutral,
                  grid.online(g, id),
                  grid.BeginLink,
                ),
                destroy,
              ]
            }
          }
      }
    }
    grid.Clash(i) ->
      case list.first(list.drop(g.plan.supply.crossings, i)) {
        Ok(c) -> [switch(m, grid.crossing_line(c, own))]
        _ -> []
      }
    grid.Wire(a, z) ->
      case grid.line(b, a, z) {
        Ok(l) if l.rating > 0 ->
          case grid.owner(b, l) == Some(own), grid.upgrading(b, a, z) {
            False, _ -> []
            True, True -> [
              tool("Stop", "upgrade", ui.ColorOrange, True, grid.Upgrade),
            ]
            True, _ -> {
              let wider =
                tool("Upgrade", "Capacity", ui.ColorOrange, True, grid.Upgrade)
              case m.phase {
                live.Live -> [
                  wider,
                  tool("Boost", "×2", ui.ColorTeal, True, grid.Boost),
                  switch(m, l),
                ]
                _ -> [wider, switch(m, l)]
              }
            }
          }
        _ -> []
      }
    grid.Linking(_) | grid.Aim(_) -> [back]
    _ -> []
  }
}

fn switch(m: Model, l: grid.Link) {
  let label = case grid.paused(m.game.plan.board, l) {
    True -> "Switch on"
    False -> "Switch off"
  }
  tool(
    label,
    "",
    ui.ColorNeutral,
    m.phase == live.Live || grid.can_switch(m.game, l),
    grid.ToggleLine(l.a, l.b),
  )
}

fn holding(m: Model, p: grid.Press) {
  let b = m.game.plan.board
  let value = case p.command {
    "hold_attack" -> "Attack range " <> num(grid.reach(b, p.a))
    "hold_shield" -> "Shield width " <> num(2 * grid.span(b, p.a))
    "hold_storage" -> "Storage capacity " <> energy(grid.storage_size(b, p.a))
    "hold_core" ->
      "Core output " <> energy(grid.production(grid.node(b, p.a).invest))
    "hold_line" ->
      case grid.line(b, p.a, p.b) {
        Ok(l) -> "Line capacity " <> energy(grid.width_of(b, l))
        _ -> ""
      }
    _ -> ""
  }
  case value, m.phase {
    "", _ -> "Slide onto a field and hold\nAttack · Shield · Storage"
    _, live.Local -> value <> "\nRelease to order this turn"
    _, _ ->
      value
      <> " · Release to stop\n"
      <> case
        p.a == p.b && !grid.core(p.a) && grid.available(m.game, p.a) == 0
      {
        True -> "Waiting for power"
        False -> "Collecting power"
      }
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
        0, _ -> "Core offline · Select it to stop"
        _, _ -> energy(left) <> " / " <> energy(total)
      }
    }
    _, _ -> board.hint(g)
  }
}

fn console_bar(m: Model) {
  let g = m.game
  let held = case g.press {
    Some(p) -> p.held
    None -> False
  }
  let info = case g.press {
    Some(p) if p.held -> holding(m, p)
    _ -> console_text(m)
  }
  let controls = case held {
    True -> []
    False -> actions(m)
  }
  let inspected = case g.selected {
    grid.Focus(_) | grid.Wire(..) | grid.Clash(_) -> True
    _ -> False
  }
  h.div(
    [
      a.classes([
        #("grid-console", True),
        #("grid-local", m.phase == live.Local),
      ]),
    ],
    [
      h.div([a.class("grid-inspect")], [
        case inspected {
          True -> ui.close_button("Close selection", Action(grid.Cancel))
          False -> element.map(board.tray(g), Action)
        },
        h.div(
          [
            a.class(
              "min-w-0 flex-1 text-xs leading-[15px] sm:text-sm whitespace-pre-line text-zinc-100",
            ),
          ],
          [text(info)],
        ),
      ]),
      h.div(
        [
          a.class("grid-orders"),
          a.role("group"),
          a.attribute("aria-label", "Grid actions"),
        ],
        controls,
      ),
      case m.phase {
        live.Local ->
          h.div([a.class("grid-turn")], [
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
  let hold = case m.phase {
    live.Local ->
      "Release on a field to order work for the turn. Undo changes before ending your turn."
    _ ->
      "Stay on a field to spend incoming power. Lift to stop. Paid dots finish their trip. Hold a core or conduit to upgrade it directly."
  }
  sheet(
    "How to play",
    [
      ui.help_text(
        "Tap to inspect. Drag from a node to build or link. Hold still, then slide to Attack, Shield or Storage. "
        <> hold,
      ),
      ui.help_text(
        "Every junction starts at zero. Tap an action below the board to spend the shown energy. You can add all three abilities to one node. Work pauses the node. Costs rise exponentially.",
      ),
      ui.help_text(
        "Attack fires automatically. Aim marks a target. A shot costs 1 energy, each 45° turn costs one dot. 10 dots = 1 energy.",
      ),
      ui.help_text(
        "Charge Shield to widen the wall. Each shield dot stops 3 enemy dots. Hits consume up to 1.25 shield energy. At zero width nothing is blocked.",
      ),
      ui.help_text(
        "Storage fills from spare power. Watch the gold ring. Five hits remove a junction and its lines. Cores have 60 HP.",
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
