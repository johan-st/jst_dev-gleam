//// A local supply-line match. Both players share the same board and screen.

import games/grid.{type Point, type Side, Pink, Point, Teal}
import gleam/dict
import gleam/int
import gleam/list
import gleam/option.{type Option, None, Some}
import gleam/set.{type Set}
import gleam/string
import lustre/attribute.{attribute as attr} as a
import lustre/element.{type Element}
import lustre/element/html.{text} as h
import lustre/element/svg
import routes
import view/ui

fn name(side: Side) -> String {
  case side {
    Teal -> "Teal"
    Pink -> "Pink"
  }
}

fn color(side: Side) -> ui.Color {
  case side {
    Teal -> ui.ColorTeal
    Pink -> ui.ColorPink
  }
}

fn ink(side: Side) -> String {
  case side {
    Teal -> "text-teal-300"
    Pink -> "text-pink-400"
  }
}

fn column(x: Int) -> String {
  string.slice("ABCDEFGHI", x, 1)
}

fn coordinate(p: Point) -> String {
  column(p.x) <> int.to_string(p.y + 1)
}

fn is_core(p: Point) -> Bool {
  p == grid.core(Teal) || p == grid.core(Pink)
}

/// Distinct outlines identify the two sides without relying on colour.
/// Double rings identify the cores. Numbers are the supply held here.
pub fn piece(side: Side, supply: String, core: Bool) -> Element(msg) {
  let shape = case side {
    Teal -> "M50 18a32 32 0 1 1 0 64a32 32 0 1 1 0-64Z"
    Pink -> "M39 13H61L87 39V61L61 87H39L13 61V39Z"
  }
  h.svg(
    [
      a.class("w-full " <> ink(side)),
      attr("aria-hidden", "true"),
      attr("viewBox", "0 0 100 100"),
    ],
    [
      case core {
        False -> element.none()
        True ->
          svg.path([
            attr("d", shape),
            attr("transform", "translate(50 50) scale(1.24) translate(-50 -50)"),
            attr("fill", "none"),
            attr("stroke", "currentColor"),
            attr("stroke-width", "3"),
          ])
      },
      svg.path([
        attr("d", shape),
        a.class("fill-zinc-950"),
        attr("stroke", "currentColor"),
        attr("stroke-width", "4"),
      ]),
      svg.path([
        attr("d", shape),
        attr("fill", "currentColor"),
        attr("opacity", case core {
          True -> ".35"
          False -> ".14"
        }),
      ]),
      svg.text(
        [
          attr("x", "50"),
          attr("y", "52"),
          attr("text-anchor", "middle"),
          attr("dominant-baseline", "middle"),
          attr("font-size", case string.length(supply) {
            n if n >= 3 -> int.to_string(78 / n)
            _ -> "36"
          }),
          a.class("font-mono font-semibold fill-zinc-100"),
        ],
        supply,
      ),
    ],
  )
}

fn centre(index: Int) -> String {
  int.to_string(index * 100 + 50)
}

fn conduit(
  from: Point,
  to: Point,
  side: Side,
  flowing: Bool,
  planned: Bool,
) -> Element(msg) {
  let line =
    "M"
    <> centre(from.x)
    <> " "
    <> centre(from.y)
    <> "L"
    <> centre(to.x)
    <> " "
    <> centre(to.y)
  let rotation = case to.x - from.x, to.y - from.y {
    0, 1 -> "90"
    0, _ -> "-90"
    1, 0 -> "0"
    1, 1 -> "45"
    1, _ -> "-45"
    _, 0 -> "180"
    _, 1 -> "135"
    _, _ -> "-135"
  }
  let midpoint = fn(a, b) { int.to_string(50 * { a + b + 1 }) }
  svg.g(
    [
      a.class(case planned, flowing {
        True, _ -> "text-zinc-100"
        _, False -> "text-zinc-600"
        _, _ -> ink(side)
      }),
      attr("stroke", "currentColor"),
    ],
    [
      svg.path([
        attr("d", line),
        attr("stroke-width", "14"),
        attr("opacity", ".18"),
      ]),
      svg.path([attr("d", line), attr("stroke-width", "4")]),
      case flowing {
        False -> element.none()
        True ->
          svg.path([
            attr("d", line),
            attr("pathLength", "100"),
            attr("stroke-width", "8"),
            attr("stroke-dasharray", "9 91"),
            a.class("grid-pulse"),
          ])
      },
      svg.path([
        attr("d", "M-6 -9L5 0L-6 9"),
        attr("stroke-width", "5"),
        attr("fill", "none"),
        attr(
          "transform",
          "translate("
            <> midpoint(from.x, to.x)
            <> " "
            <> midpoint(from.y, to.y)
            <> ") rotate("
            <> rotation
            <> ")",
        ),
      ]),
    ],
  )
}

fn wiring(
  model: grid.Model,
  board: grid.Board,
  live: Set(Point),
) -> Element(msg) {
  let lines =
    dict.to_list(board)
    |> list.flat_map(fn(pair) {
      let #(p, node) = pair
      let flowing = set.contains(live, p) && grid.share(node) > 0
      list.map(node.outlets, fn(to) {
        conduit(p, to, node.owner, flowing, model.plan == grid.Connect(p, to))
      })
    })
  h.svg(
    [
      a.class("absolute inset-0 w-full pointer-events-none"),
      attr("aria-hidden", "true"),
      attr("viewBox", "0 0 900 700"),
    ],
    lines,
  )
}

fn glyph(
  p: Point,
  node: Result(grid.Node, Nil),
  open: Bool,
  side: Side,
) -> Element(msg) {
  case node, open {
    Ok(n), _ -> piece(n.owner, int.to_string(n.supply), is_core(p))
    Error(_), True ->
      h.svg(
        [
          attr("aria-hidden", "true"),
          a.class("w-full " <> ink(side)),
          attr("viewBox", "0 0 100 100"),
        ],
        [
          svg.circle([
            attr("cx", "50"),
            attr("cy", "50"),
            attr("r", "23"),
            attr("fill", "currentColor"),
            attr("opacity", ".1"),
          ]),
          svg.path([
            attr("d", "M38 50h24M50 38v24"),
            attr("stroke", "currentColor"),
            attr("stroke-width", "4"),
          ]),
        ],
      )
    _, _ ->
      h.span([a.class("w-[9%] aspect-square rounded-full bg-zinc-600")], [])
  }
}

fn label(
  p: Point,
  node: Result(grid.Node, Nil),
  choice: Option(grid.Plan),
  online: Bool,
  side: Side,
) -> String {
  let description = case node {
    Error(_) -> ""
    Ok(n) ->
      " "
      <> name(n.owner)
      <> case is_core(p) {
        True -> " core"
        False -> " node"
      }
      <> " · "
      <> int.to_string(n.supply)
      <> " supply"
      <> case online {
        True -> ""
        False -> " · offline"
      }
  }
  coordinate(p)
  <> description
  <> case choice, node {
    Some(grid.Idle), _ -> " · Deselect"
    Some(grid.Site(_)), _ -> " · Place node"
    Some(grid.Source(_)), _ -> " · Start conduit"
    Some(grid.Connect(..)), Ok(n) if n.owner != side -> " · Attack"
    Some(grid.Connect(..)), Error(_) -> " · Place and connect"
    Some(grid.Connect(..)), _ -> " · Connect"
    None, _ -> ""
  }
}

fn board(model: grid.Model, mini: Bool) -> Element(grid.Msg) {
  let side = grid.active(model)
  let choices = grid.choices(model)
  let online =
    set.union(grid.powered(model.board, Teal), grid.powered(model.board, Pink))
  let display = grid.preview(model)
  let cells =
    list.range(0, grid.width * grid.height - 1)
    |> list.map(fn(index) {
      let p = Point(index % grid.width, index / grid.width)
      let node = dict.get(display, p)
      let choice = choices(p)
      let enabled = choice != None
      let connected = set.contains(online, p) || !dict.has_key(model.board, p)
      let content = glyph(p, node, enabled && !mini, side)
      case mini {
        True ->
          h.div([a.class("relative grid place-items-center aspect-square")], [
            content,
          ])
        False -> {
          let target = case choice {
            Some(grid.Connect(..)) -> True
            _ -> False
          }
          let selected = choice == Some(grid.Idle)
          let content =
            h.span(
              [
                a.classes([
                  #("grid w-full place-items-center", True),
                  #("opacity-40", !connected),
                  #(
                    "bg-orange-400/20 ring-1 ring-inset ring-orange-300",
                    target && dict.has_key(display, p),
                  ),
                ]),
              ],
              [content],
            )
          h.div([a.class("relative")], [
            case p.y {
              0 ->
                h.span([a.class("grid-axis bottom-full")], [text(column(p.x))])
              _ -> element.none()
            },
            case p.x {
              0 ->
                h.span(
                  [a.class("grid-axis right-full top-1/2 -translate-y-1/2")],
                  [text(int.to_string(p.y + 1))],
                )
              _ -> element.none()
            },
            ui.board_cell(
              label(p, node, choice, connected, side),
              selected,
              !enabled,
              grid.Pick(p),
              content,
            ),
          ])
        }
      }
    })
  h.div(
    [a.class("grid-frame"), a.role("group"), attr("aria-label", "Grid board")],
    [
      h.div([a.class("grid-field relative grid grid-cols-9")], [
        wiring(model, display, online),
        ..cells
      ]),
    ],
  )
}

/// The directory uses the opening position without clickable cells.
pub fn feature() -> ui.GameCard(grid.Msg) {
  ui.GameCard(
    route: routes.Grid,
    title: "Grid",
    subtitle: "Supply lines",
    players: "2 local players",
    detail: "Prototype",
    description: "Lay conduits, combine supply lines and capture the opposing core.",
    link: "Play Grid →",
    preview: board(grid.init(), True),
  )
}

fn report(move: grid.Delivery) -> String {
  let route =
    coordinate(move.from)
    <> " → "
    <> coordinate(move.to)
    <> " · "
    <> int.to_string(move.amount)
  case move.defense {
    None -> route <> " supply"
    Some(n) ->
      route
      <> " vs "
      <> int.to_string(n)
      <> case move.amount > n {
        True -> " · Capture"
        False -> " · Defended"
      }
  }
}

fn instruction(model: grid.Model) -> String {
  case model.plan {
    grid.Idle ->
      "Pick a + to place a node, or start a conduit from one of your nodes."
    grid.Site(p) -> "Choose a highlighted node to feed " <> coordinate(p) <> "."
    grid.Source(p) ->
      "Choose a neighbour to receive supply from " <> coordinate(p) <> "."
    grid.Connect(..) -> {
      let assert Some(move) = grid.delivery(model)
      report(move)
    }
  }
}

fn controls(model: grid.Model) -> Element(grid.Msg) {
  let side = grid.active(model)
  let won = grid.won(model.board)
  let normal = ui.ButtonStateNormal
  let disabled = ui.ButtonStateDisabled
  let #(heading, prompt, buttons) = case model.confirming, won {
    True, _ -> #(
      "Restart Grid?",
      "Both networks will return to their starting positions.",
      [
        ui.button_on_click(
          "Cancel",
          ui.ColorNeutral,
          normal,
          grid.ConfirmRestart(False),
        ),
        ui.button_on_click("Restart", ui.ColorRed, normal, grid.Restart),
      ],
    )
    _, True -> #(
      name(side) <> " wins",
      "Both cores belong to " <> name(side) <> ".",
      [ui.button_on_click("Play again", color(side), normal, grid.Restart)],
    )
    _, _ -> {
      let end_state = case model.plan {
        grid.Idle | grid.Connect(..) -> normal
        _ -> disabled
      }
      #(name(side) <> "’s turn", instruction(model), [
        ui.button_on_click(
          "Undo",
          ui.ColorNeutral,
          case model.plan {
            grid.Idle -> disabled
            _ -> normal
          },
          grid.Undo,
        ),
        ui.button_on_click("End turn", color(side), end_state, grid.EndTurn),
      ])
    }
  }
  ui.panel_card("grid-turn", [
    h.div(
      [
        attr("aria-live", "polite"),
        attr("aria-atomic", "true"),
        a.class("space-y-3 pt-2"),
      ],
      [
        ui.flex_between(
          h.h2([a.class("text-xl font-semibold " <> ink(side))], [text(heading)]),
          ui.status_badge("Turn " <> int.to_string(model.turn), ui.ColorNeutral),
        ),
        h.p([a.class("text-sm text-zinc-300 min-h-10")], [text(prompt)]),
      ],
    ),
    h.div([a.class("mt-4 grid grid-flow-col auto-cols-fr gap-3")], buttons),
  ])
}

fn rules(model: grid.Model) -> Element(grid.Msg) {
  ui.disclosure(
    "How to play",
    ui.Plain("game-rules"),
    model.rules_open,
    grid.ToggleRules,
    [
      h.div([a.class("mt-3 space-y-3 text-sm text-zinc-300 leading-relaxed")], [
        h.p([], [
          text(
            "Take turns on this device. Capture the enemy core, marked by a double outline, to win. Refreshing starts a new match.",
          ),
        ]),
        h.p([], [
          text(
            "Build one conduit per turn. Connect a live node to any neighbour, including diagonals. Empty sites become nodes. You can merge lines or fork them, but loops are blocked.",
          ),
        ]),
        h.p([], [
          text(
            "Each number is stored supply. End turn moves your supply one step along the arrows, then your core gains "
            <> int.to_string(grid.production)
            <> ". Forks split evenly and keep the remainder. End a turn without building to stockpile.",
          ),
        ]),
        h.p([], [
          text(
            "To attack, connect to an enemy node. Supply cancels one for one. Send more than the defender holds to capture it and cut its old lines. Otherwise your new conduit breaks.",
          ),
        ]),
        h.p([], [
          text(
            "Dim nodes keep their supply but cannot send until reconnected to their core.",
          ),
        ]),
      ]),
    ],
  )
}

fn network(model: grid.Model, side: Side) -> Element(grid.Msg) {
  let supply =
    dict.fold(model.board, 0, fn(total, _, n) {
      case n.owner == side {
        True -> total + n.supply
        False -> total
      }
    })
  ui.participant(
    piece(side, "", True),
    name(side),
    name(side) <> " network",
    grid.active(model) == side,
    Some(int.to_string(supply) <> " supply"),
  )
}

/// Show the same match across local navigation and unrelated site updates.
pub fn view(model: grid.Model) -> Element(grid.Msg) {
  h.div([], [
    ui.context_heading(
      "Games",
      routes.Games,
      "Grid",
      "grid-title",
      h.p([a.class("italic font-light text-zinc-400 text-sm sm:text-lg")], [
        text("Local play · 2 players"),
      ]),
    ),
    h.div([a.class("game-play")], [
      h.div([a.class("space-y-3")], [
        board(model, False),
        ui.flex_between(network(model, Teal), network(model, Pink)),
      ]),
      h.aside([a.class("space-y-5 min-w-0")], [
        controls(model),
        h.div([a.class("space-y-2")], [
          h.h3([a.class("font-semibold")], [text("Capture the opposing core")]),
          ui.help_text(
            "Numbers show supply. End your turn to move it one step along each conduit.",
          ),
          case model.last {
            Some(move) -> ui.help_text("Last turn · " <> report(move))
            None -> element.none()
          },
        ]),
        rules(model),
        case model.confirming || grid.won(model.board) {
          True -> element.none()
          False ->
            ui.quiet_action(
              "Restart",
              "Restart game",
              grid.ConfirmRestart(True),
            )
        },
      ]),
    ]),
  ])
}
