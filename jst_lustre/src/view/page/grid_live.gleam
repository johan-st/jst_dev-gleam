//// Live and turn-based Grid share placement, inspection and board controls.

import games/grid
import games/grid_live.{type Model, type Msg, Action} as live
import gleam/dict
import gleam/int
import gleam/list
import gleam/option.{Some}
import gleam/result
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
      "You’ll play Pink. The clock starts when you join.",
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
      "Overload the rival core",
      "Build supply lines, charge junctions and deliver 5 energy in one attack.",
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
          "Both sides play at once. Matches last up to 5 minutes. No account needed.",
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
            "Pull from your core to open ground. A junction costs 1 plus 0.01 per unit of line. Your builds share power automatically.",
            "The core produces 4 over 5 seconds. New conduits carry 1 per 5 seconds. Retrace the line to double capacity. A gold ring stores up to 2 spare energy.",
            "Tap the core to upgrade. Each step needs one more connected junction. Your network stops working for 8 seconds. Stored charge still defends each junction.",
            "Pull from a junction to an enemy node. Widen your supply and attack lines. Tap the target to see how much can reach it.",
            "Overload commits your power for 5 seconds. The pulse takes the junction on arrival, cutting its old lines. Deliver 5 to the core to win. Simultaneous wins and timeouts are draws.",
            "Each orange × cancels 1 capacity and 1 power on both sides. Tap it to inspect or switch off your line. Flow shows current use. Available shows power you can deliver in one 5-second cycle.",
          ],
          fn(t) { h.p([], [text(t)]) },
        ),
      ),
    ],
  )
}

fn participant(m: Model, id: Int) {
  let n = grid.node(m.game.start, id)
  let title = case m.frame.computer && id == 1 {
    True -> "CPU"
    False -> team(id)
  }
  let info = case live.value(m.frame.offline, id) > m.frame.tick {
    True -> "Offline"
    False -> num(n.level * 4) <> " / 5s"
  }
  ui.participant(
    board.piece(n.owner, "", True, 0),
    title,
    team(id) <> " core",
    id == m.role,
    Some(info),
  )
}

fn clock(tick: Int) {
  let left = int.max(0, { 3000 - tick + 9 } / 10)
  num(left / 60)
  <> ":"
  <> case left % 60 {
    x if x < 10 -> "0" <> num(x)
    x -> num(x)
  }
}

fn seconds(ticks: Int) {
  num({ ticks + 9 } / 10) <> "s"
}

fn close_selection(title: String) {
  ui.flex_between(
    h.h3([a.class("font-semibold")], [text(title)]),
    ui.close_button("Close selection", Action(grid.Cancel)),
  )
}

fn detail(title: String, tip: String, actions: List(Element(Msg))) {
  h.div([a.class("space-y-2")], [
    close_selection(title),
    ui.help_text(tip),
    h.div([a.class("flex flex-wrap gap-2")], actions),
  ])
}

fn focus(m: Model, id: Int) {
  let g = m.game
  let n = grid.node(g.start, id)
  let own = n.owner == live.seat(m.role)
  let local = energy(grid.available(g, id))
  let title =
    case n.owner {
      grid.Teal -> "Teal"
      grid.Pink -> "Pink"
    }
    <> case grid.core(id) {
      True -> " core"
      False -> " junction"
    }
  let connect = ui.quiet_action("Connect", "Connect", Action(grid.BeginLink))
  case
    list.find(g.start.projects, fn(p) { p.junction && p.to == id }),
    own,
    grid.core(id)
  {
    Ok(p), _, _ ->
      detail(
        "Building junction",
        num(grid.progress(p)) <> "% · " <> energy(p.left) <> " energy left",
        [],
      )
    _, False, _ -> {
      let cost = grid.available(g, id) + grid.unit
      let reach = dict.get(m.frame.reach, id) |> result.unwrap(0)
      let tip = case reach == 0 {
        True -> "Connect a powered junction to this target."
        False ->
          case reach < cost {
            True ->
              energy(cost - reach) <> " short. Widen a line or wait for charge."
            False -> "Overload takes 5 seconds."
          }
      }
      detail(
        title,
        "Can deliver "
          <> energy(reach)
          <> " · Need "
          <> energy(cost)
          <> ". "
          <> tip,
        case reach >= cost {
          True -> [
            button(
              "Overload · " <> energy(cost),
              ui.ColorOrange,
              Action(grid.Overload),
            ),
          ]
          False -> []
        },
      )
    }
    _, _, True -> {
      let need = n.level - m.frame.connected
      let tip = case n.level, need {
        5, _ -> "Maximum core level."
        _, 1 -> "Connect 1 more junction to upgrade."
        _, n if n > 1 -> "Connect " <> num(n) <> " more junctions to upgrade."
        _, _ -> "Upgrading takes your core offline for 8 seconds."
      }
      let upgrade = case n.level < 5 {
        False -> element.none()
        True ->
          ui.form_checkbox(
            "Upgrade to " <> num({ n.level + 1 } * 4) <> " / 5s",
            "grid-live-upgrade",
            need <= 0,
            False,
            fn(v) { Action(grid.CheckUpgrade(v)) },
          )
      }
      detail(title, local <> " available. " <> tip, [upgrade, connect])
    }
    _, _, _ ->
      detail(
        title,
        local
          <> " available · "
          <> energy(grid.stored(g, id))
          <> " / 2 stored. Pull to build or attack.",
        [connect],
      )
  }
}

fn wire(m: Model, l: grid.Link) {
  let g = m.game
  let title = "Conduit · " <> num(l.rating) <> " / 5s"
  let switch = case
    grid.owner(g.start, l) == Some(live.seat(m.role)) && l.rating > 0
  {
    False -> element.none()
    True ->
      button(
        case grid.paused(g.start, l) {
          True -> "Switch on"
          False -> "Switch off"
        },
        ui.ColorNeutral,
        Action(grid.ToggleLine(l.a, l.b)),
      )
  }
  case grid.project(g.start, l.a, l.b) {
    Ok(p) ->
      detail(
        "Building conduit",
        num(grid.progress(p)) <> "% · " <> energy(p.left) <> " energy left",
        [switch],
      )
    Error(_) -> {
      let widen = case grid.redraw(g, l.a, l.b) {
        Ok(q) if l.rating < 32 ->
          button(
            "Widen to " <> num(q.rating),
            color(m.role),
            live.Widen(l.a, l.b),
          )
        _ -> element.none()
      }
      detail(
        title,
        energy(grid.capacity(g, l))
          <> " usable · "
          <> energy(int.absolute_value(grid.current(g, l)))
          <> " flowing",
        [widen, switch],
      )
    }
  }
}

fn selected(m: Model) {
  let g = m.game
  case g.selected {
    grid.Focus(id) -> focus(m, id)
    grid.Wire(a, b) ->
      case grid.line(g.start, a, b) {
        Ok(l) -> wire(m, l)
        Error(_) -> element.none()
      }
    grid.Clash(i) ->
      case list.first(list.drop(g.plan.supply.crossings, i)) {
        Ok(c) ->
          h.div([a.class("space-y-2")], [
            ui.help_text(case c.live {
              True -> "Crossing cancels 1 on each line."
              False -> "Crossing inactive."
            }),
            wire(m, grid.crossing_line(c, live.seat(m.role))),
          ])
        Error(_) -> element.none()
      }
    grid.Idle ->
      ui.help_text(case m.frame.connected {
        0 ->
          "Pull from your core to build a junction. Power flows automatically."
        _ ->
          "Retrace a line to widen it. Pull from a junction to attack. Tap your core to upgrade."
      })
    _ ->
      h.div([a.class("space-y-1")], [
        ui.help_text(board.hint(g)),
        ui.quiet_action("Cancel", "Cancel placement", Action(grid.Cancel)),
      ])
  }
}

fn panel(m: Model) {
  let f = m.frame
  let side = m.role
  let other = case side {
    1 -> 0
    _ -> 1
  }
  let sleeping = live.value(f.offline, side) - f.tick
  let firing = live.value(f.hits, side) - f.tick
  let enemy = live.value(f.hits, other) - f.tick
  let state = case f.winner, f.ready, side {
    2, _, _ -> "Draw"
    n, _, _ if n >= 0 -> team(n) <> " wins"
    _, False, _ -> "Waiting for a player"
    _, _, 2 -> "Spectating"
    _, _, _ -> "You play " <> team(side)
  }
  let content = case m.online, f.winner, f.ready, side, m.game.confirming {
    False, _, _, _, _ -> [ui.help_text("Reconnecting…")]
    _, w, _, _, _ if w >= 0 -> [
      ui.help_text(case w {
        2 -> "Time expired or both cores fell together."
        _ -> "Match finished."
      }),
      case side, f.requested {
        2, _ -> element.none()
        _, True -> ui.help_text("Waiting for the other player.")
        _, _ -> button("Play again", color(side), live.PlayAgain)
      },
      button("Back to setup", ui.ColorNeutral, live.Exit),
    ]
    _, _, False, 0, _ -> [
      ui.help_text(
        "Send the private link. The clock starts when your opponent joins.",
      ),
      ui.copy_field(
        "Player link",
        m.join,
        m.copied == m.join,
        live.Copy(m.join),
      ),
    ]
    _, _, False, _, _ -> [
      ui.help_text("The clock starts when both players join."),
    ]
    _, _, _, 2, _ -> [ui.help_text("Watching the live network.")]
    _, _, _, _, True -> [
      ui.help_text("Resign this match? Your opponent wins."),
      button(
        "Keep playing",
        ui.ColorNeutral,
        Action(grid.ConfirmRestart(False)),
      ),
      button("Resign", ui.ColorRed, live.Resign),
    ]
    _, _, _, _, _ -> [
      case enemy > 0 {
        True ->
          h.p([a.class("text-sm text-orange-300 font-semibold")], [
            text(
              case live.value(f.targets, other) {
                id if id < 2 -> "Core under attack"
                id -> "Overload at junction " <> num(id + 1)
              }
              <> " · "
              <> seconds(enemy),
            ),
          ])
        False -> element.none()
      },
      case sleeping > 0, firing > 0 {
        True, _ ->
          ui.help_text(
            "Core offline · "
            <> seconds(sleeping)
            <> " until restart. Only stored charge defends.",
          )
        _, True ->
          ui.help_text(
            "Overload in flight · " <> seconds(firing) <> " to impact.",
          )
        _, _ -> selected(m)
      },
    ]
  }
  ui.panel_card("grid-live", [
    h.div([a.class("space-y-3")], [
      ui.flex_between(
        heading(state),
        ui.status_badge(clock(f.tick), color(m.role)),
      ),
      case m.notice != "" && m.online {
        True -> h.p([a.class("text-orange-300 text-sm")], [text(m.notice)])
        False -> element.none()
      },
      ..content
    ]),
  ])
}

fn running(m: Model) {
  h.div([], [
    ui.context_heading(
      "Games",
      routes.Games,
      "Grid",
      "grid-title",
      h.div([a.class("flex items-center gap-3 sm:gap-6")], [
        participant(m, 0),
        participant(m, 1),
      ]),
    ),
    h.div([a.class("game-play")], [
      element.map(board.field(m.game, False), Action),
      h.aside([a.class("min-w-0 space-y-4")], [
        h.div([a.class("grid-actions space-y-4")], [
          panel(m),
          case m.watch != "" && m.frame.winner < 0 {
            True ->
              ui.copy_field(
                "Spectator link",
                m.watch,
                m.copied == m.watch,
                live.Copy(m.watch),
              )
            False -> element.none()
          },
          instructions(m),
          case m.frame.winner >= 0, m.frame.ready, m.role == 2 {
            True, _, _ -> element.none()
            _, True, False ->
              ui.quiet_action(
                "Resign",
                "Resign match",
                Action(grid.ConfirmRestart(True)),
              )
            _, _, _ ->
              ui.quiet_action("Back to setup", "Back to setup", live.Exit)
          },
        ]),
      ]),
    ]),
  ])
}

/// Real time is the default. Local turns stay available on the same board.
pub fn view(m: Model) -> Element(Msg) {
  case m.phase {
    live.Local ->
      h.div([], [
        element.map(board.view(m.game), Action),
        ui.quiet_action("Back to setup", "Back to setup", live.Exit),
      ])
    live.Live -> running(m)
    _ -> setup(m)
  }
}
