//// Free placement on a single responsive field, shared by touch, pointer
//// and keyboard. SVG draws range and current. Native buttons select devices.

import games/grid.{
  type Model, type Msg, type Point, type Side, Pink, Point, Teal,
}
import games/grid/power
import gleam/dict
import gleam/dynamic.{type Dynamic}
import gleam/dynamic/decode
import gleam/float
import gleam/int
import gleam/list
import gleam/option.{type Option, None, Some}
import gleam/set
import lustre/attribute.{type Attribute, attribute as attr} as a
import lustre/element.{type Element}
import lustre/element/html.{text} as h
import lustre/element/svg
import lustre/event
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

fn num(i: Int) -> String {
  int.to_string(i)
}

fn percent(i: Int, size: Int) -> String {
  float.to_string(int.to_float(i * 100) /. int.to_float(size)) <> "%"
}

fn position(p: Point) -> Attribute(msg) {
  a.style([
    #("left", percent(p.x, grid.width)),
    #("top", percent(p.y, grid.height)),
  ])
}

/// Round and octagonal terminals distinguish the players. A double
/// outline marks the original generator. The number is energy per turn.
pub fn piece(side: Side, level: String, core: Bool) -> Element(msg) {
  let shape = case side {
    Teal -> "M50 14a36 36 0 1 1 0 72a36 36 0 1 1 0-72Z"
    Pink -> "M37 15H63L85 37V63L63 85H37L15 63V37Z"
  }
  h.svg(
    [
      a.class("block w-full " <> ink(side)),
      attr("aria-hidden", "true"),
      attr("viewBox", "0 0 100 100"),
      attr("fill", "none"),
    ],
    [
      case core {
        False -> element.none()
        True ->
          svg.path([
            attr("d", shape),
            attr("transform", "translate(-11 -11) scale(1.22)"),
            attr("stroke", "currentColor"),
            attr("stroke-width", "3"),
          ])
      },
      svg.path([
        attr("d", shape),
        a.class("fill-zinc-950"),
        attr("stroke", "currentColor"),
        attr("stroke-width", "3"),
      ]),
      svg.path([
        attr("d", shape),
        attr("fill", "currentColor"),
        attr("opacity", case level {
          "0" -> ".06"
          _ -> ".23"
        }),
      ]),
      svg.text(
        [
          attr("x", "50"),
          attr("y", "52"),
          attr("text-anchor", "middle"),
          attr("dominant-baseline", "middle"),
          attr("font-size", "39"),
          a.class("font-mono font-semibold fill-zinc-100"),
        ],
        level,
      ),
    ],
  )
}

fn range(n: grid.Node, strong: Bool) -> Element(msg) {
  svg.circle([
    attr("cx", num(n.at.x)),
    attr("cy", num(n.at.y)),
    attr("r", num(grid.reach)),
    a.class(ink(n.owner)),
    attr("fill", "currentColor"),
    attr("fill-opacity", case strong {
      True -> ".065"
      False -> ".015"
    }),
    attr("stroke", "currentColor"),
    attr("stroke-width", "2"),
    attr("stroke-dasharray", "9 8"),
    attr("stroke-opacity", case strong {
      True -> ".7"
      False -> ".22"
    }),
  ])
}

fn ranges(model: Model) -> List(Element(Msg)) {
  case model.selected {
    grid.Linking(id) | grid.Pulling(id, _) -> [
      range(grid.node(model.start, id), True),
    ]
    grid.Focus(id) -> {
      let n = grid.node(model.plan.board, id)
      let active =
        grid.online(model, id) && power.available(model.plan.net, id) > 0
      [range(n, active)]
    }
    grid.Wire(..) -> []
    _ -> {
      let live = grid.feeders(model)
      let other = case grid.active(model) {
        Teal -> 1
        Pink -> 0
      }
      let faint = case model.turn <= 2 {
        True -> [range(grid.node(model.start, other), False)]
        False -> []
      }
      list.append(faint, list.map(live, range(_, True)))
    }
  }
}

fn path(from: Point, to: Point) -> String {
  "M"
  <> num(from.x)
  <> " "
  <> num(from.y)
  <> "L"
  <> num(to.x)
  <> " "
  <> num(to.y)
}

// A free placement can land directly on a line label, or two lines can
// cross at their midpoints. Bend the newer line to keep both targets usable.
type Trace {
  Trace(link: grid.Link, center: Point)
}

fn traces(board: grid.Board) -> List(Trace) {
  let nodes = dict.values(board.nodes)
  use placed, l <- list.fold_right(board.links, [])
  let a = grid.node(board, l.a).at
  let b = grid.node(board, l.b).at
  let mid = Point({ a.x + b.x } / 2, { a.y + b.y } / 2)
  let dx = b.x - a.x
  let dy = b.y - a.y
  let length = int.max(int.absolute_value(dx), int.absolute_value(dy))
  let x = dy * 80 / length
  let y = dx * 80 / length
  let options = [mid, Point(mid.x + x, mid.y - y), Point(mid.x - x, mid.y + y)]
  let clear =
    list.find(options, fn(p) {
      p.x >= 40
      && p.x <= grid.width - 40
      && p.y >= 40
      && p.y <= grid.height - 40
      && !list.any(nodes, fn(n) {
        n.id != l.a && n.id != l.b && grid.distance2(p, n.at) < 70 * 70
      })
      && !list.any(placed, fn(t: Trace) {
        grid.distance2(p, t.center) < 60 * 60
      })
    })
  let center = case clear {
    Ok(p) -> p
    Error(_) -> mid
  }
  [Trace(l, center), ..placed]
}

fn wire(model: Model, trace: Trace) -> Element(Msg) {
  let Trace(l, center) = trace
  let board = model.plan.board
  let a = grid.node(board, l.a)
  let b = grid.node(board, l.b)
  let flow = grid.current(model, l)
  let #(from, to) = case flow < 0 {
    True -> #(b.at, a.at)
    False -> #(a.at, b.at)
  }
  // The quadratic's halfway point must coincide with the capacity button.
  let cx = 2 * center.x - { from.x + to.x } / 2
  let cy = 2 * center.y - { from.y + to.y } / 2
  let d =
    "M"
    <> num(from.x)
    <> " "
    <> num(from.y)
    <> "Q"
    <> num(cx)
    <> " "
    <> num(cy)
    <> " "
    <> num(to.x)
    <> " "
    <> num(to.y)
  let color = case model.selected == grid.Wire(l.a, l.b), a.owner == b.owner {
    True, _ -> "text-zinc-100"
    _, False -> "text-orange-300"
    _, _ -> ink(a.owner)
  }
  let progress = case grid.project(board, l.a, l.b) {
    Error(_) -> element.none()
    Ok(p) -> {
      let done = grid.progress(board, l, p)
      let reverse = case flow < 0 {
        True -> p.from == l.a
        False -> p.from == l.b
      }
      svg.path([
        attr("d", d),
        attr("pathLength", "100"),
        attr("stroke-dasharray", num(done) <> " 100"),
        attr("stroke-dashoffset", case reverse {
          True -> num(done - 100)
          False -> "0"
        }),
        attr("stroke-width", "9"),
        a.class("stroke-orange-300"),
      ])
    }
  }
  svg.g([attr("stroke", "currentColor"), attr("fill", "none"), a.class(color)], [
    svg.path([attr("d", d), attr("stroke-width", "15"), attr("opacity", ".16")]),
    svg.path([
      attr("d", d),
      attr("stroke-width", num(int.min(l.rating + 3, 10))),
      attr("opacity", ".8"),
      attr("stroke-dasharray", case l.rating {
        0 -> "6 7"
        _ -> "none"
      }),
    ]),
    progress,
    case flow {
      0 -> element.none()
      _ ->
        svg.path([
          attr("d", d),
          attr("stroke-width", "7"),
          a.class("grid-flow stroke-zinc-50"),
        ])
    },
  ])
}

fn preview(model: Model, p: Point) -> Result(grid.Proposal, String) {
  let source = case model.selected {
    grid.Pulling(id, _) -> Some(id)
    _ -> None
  }
  grid.preview(model, source, p)
}

fn pointer_line(model: Model) -> Element(Msg) {
  case model.selected {
    grid.Aim(p) | grid.Pulling(_, p) ->
      case preview(model, p) {
        Ok(q) ->
          svg.path([
            attr("d", path(grid.node(model.start, q.from).at, q.at)),
            attr("stroke-dasharray", "10 8"),
            attr("stroke-width", "4"),
            attr("stroke", "currentColor"),
            a.class(ink(grid.active(model))),
          ])
        _ -> element.none()
      }
    _ -> element.none()
  }
}

fn sketch(model: Model, mini: Bool, lines: List(Trace)) -> Element(Msg) {
  let board = model.plan.board
  let labels = case mini {
    True -> []
    False ->
      [0, 1]
      |> list.map(fn(id) {
        let n = grid.node(board, id)
        svg.text(
          [
            attr("x", num(n.at.x)),
            attr("y", num(n.at.y + 86)),
            attr("text-anchor", "middle"),
            attr("font-size", "23"),
            attr("letter-spacing", "3"),
            a.class("font-mono fill-current " <> ink(n.owner)),
          ],
          "CORE",
        )
      })
  }
  let circles = case mini || grid.won(model.start) {
    True -> []
    False -> ranges(model)
  }
  h.svg(
    [
      attr("viewBox", "0 0 " <> num(grid.width) <> " " <> num(grid.height)),
      a.class("w-full h-full absolute inset-0 pointer-events-none"),
      attr("aria-hidden", "true"),
    ],
    [
      svg.path([
        attr("d", "M480 0V720"),
        attr("stroke-dasharray", "3 13"),
        attr("stroke-width", "2"),
        a.class("stroke-zinc-700"),
      ]),
      svg.path([
        attr("d", "M16 48V16H48M912 16H944V48M944 672V704H912M48 704H16V672"),
        attr("fill", "none"),
        attr("stroke-width", "2"),
        a.class("stroke-zinc-600"),
      ]),
      ..list.flatten([
        circles,
        labels,
        list.map(lines, wire(model, _)),
        [pointer_line(model)],
      ])
    ],
  )
}

fn pin(p: Point, small: Bool, content: Element(Msg)) -> Element(Msg) {
  h.div(
    [position(p), a.classes([#("grid-pin", True), #("grid-pin-line", small)])],
    [content],
  )
}

fn terminal(
  model: Model,
  n: grid.Node,
  mini: Bool,
  locked: Bool,
) -> Element(Msg) {
  let here =
    model.selected == grid.Focus(n.id) || model.selected == grid.Linking(n.id)
  let role = case grid.core(n.id), n.level {
    True, _ -> "core"
    _, 0 -> "junction"
    _, _ -> "generator"
  }
  let upgrading = set.contains(model.plan.upgrades, n.id)
  let building = grid.pending(model.plan.board, n.id)
  let title =
    name(n.owner)
    <> " "
    <> role
    <> " "
    <> num(n.id + 1)
    <> " · "
    <> num(n.level)
    <> " per turn"
    <> case upgrading, building {
      True, _ -> " · offline"
      _, True -> " · building"
      _, _ -> ""
    }
  let token =
    piece(
      n.owner,
      case upgrading {
        True -> "Ⅱ"
        False -> num(n.level)
      },
      grid.core(n.id),
    )
  let drag = case !mini && !locked && grid.online(model, n.id) {
    True -> [
      pointer("pointerdown", Some(n.id)),
      pointer("pointermove", Some(n.id)),
      pointer("pointerup", Some(n.id)),
      event.on("pointercancel", fn(_) { Ok(grid.Cancel) }),
    ]
    False -> []
  }
  let enabled = case model.selected {
    grid.Linking(id) -> grid.in_range(grid.node(model.start, id).at, n.at)
    _ -> True
  }
  pin(n.at, False, case mini {
    True -> token
    False ->
      ui.board_cell(
        title,
        here,
        locked || !enabled,
        grid.Pick(n.id),
        drag,
        h.span(
          [
            a.classes([
              #("block w-full", True),
              #("opacity-40", !enabled || upgrading || building),
              #("rounded-full ring-1 ring-orange-300", upgrading || building),
            ]),
          ],
          [token],
        ),
      )
  })
}

fn rating(model: Model, trace: Trace, locked: Bool) -> Element(Msg) {
  let Trace(l, center) = trace
  let a = grid.node(model.plan.board, l.a)
  let b = grid.node(model.plan.board, l.b)
  let selected = model.selected == grid.Wire(l.a, l.b)
  let #(value, suffix) = case grid.project(model.plan.board, l.a, l.b) {
    Ok(p) -> {
      let progress = num(p.total - p.left) <> "/" <> num(p.total)
      #(progress, " · building " <> progress)
    }
    Error(_) -> #(num(l.rating), "")
  }
  let label =
    "Conduit "
    <> num(l.a + 1)
    <> "–"
    <> num(l.b + 1)
    <> " · capacity "
    <> num(l.rating)
    <> suffix
  let color = case a.owner == b.owner {
    True -> ink(a.owner)
    False -> "text-orange-300"
  }
  pin(
    center,
    True,
    ui.board_cell(
      label,
      selected,
      locked,
      grid.PickLink(l.a, l.b),
      [],
      h.span(
        [
          a.class(
            "bg-zinc-900 ring-1 ring-zinc-600 px-1 text-[max(11px,1.8cqw)] font-mono leading-tight "
            <> color,
          ),
        ],
        [text(value)],
      ),
    ),
  )
}

fn ghost(model: Model) -> Element(Msg) {
  case model.selected {
    grid.Aim(p) | grid.Pulling(_, p) -> {
      let #(at, valid, junction, cost) = case preview(model, p) {
        Ok(q) -> #(q.at, True, q.junction, num(q.cost) <> " energy")
        _ -> #(p, False, True, "")
      }
      let clamped =
        Point(
          int.clamp(at.x, grid.margin, grid.width - grid.margin),
          int.clamp(at.y, grid.margin, grid.height - grid.margin),
        )
      h.div(
        [
          position(clamped),
          a.classes([
            #("grid-marker grid-ghost aspect-square rounded-full ring-2", True),
            #("ring-zinc-100", valid),
            #("ring-red-400 bg-red-500/30", !valid),
          ]),
        ],
        [
          case junction {
            True -> piece(grid.active(model), "0", False)
            False -> element.none()
          },
          case valid {
            True ->
              h.span(
                [
                  a.classes([
                    #(
                      "absolute text-xs whitespace-nowrap bg-zinc-900 text-zinc-100 px-1.5 py-0.5 left-1/2 -translate-x-1/2",
                      True,
                    ),
                    #("bottom-full mb-1", at.y > 130),
                    #("top-full mt-1", at.y <= 130),
                  ]),
                ],
                [text(cost)],
              )
            False -> element.none()
          },
        ],
      )
    }
    _ -> element.none()
  }
}

@external(javascript, "../../games/grid.ffi.mjs", "fieldPoint")
fn field_point(event: Dynamic, width: Int, height: Int) -> #(String, Int, Int)

fn pointer(kind: String, source: Option(Int)) -> Attribute(Msg) {
  use ev <- event.on(kind)
  case field_point(ev, grid.width, grid.height), kind, source {
    #("tray", _, _), "pointerup", Some(id) -> Ok(grid.Pick(id))
    #("tray", _, _), "pointerup", None -> Ok(grid.TapTray)
    #("field", x, y), "pointermove", Some(id) ->
      Ok(grid.Stretch(id, Point(x, y)))
    #("field", x, y), "pointerup", Some(id) -> Ok(grid.Release(id, Point(x, y)))
    #("field", x, y), "pointermove", None -> Ok(grid.Drag(Point(x, y)))
    #("field", x, y), _, None -> Ok(grid.Drop(Point(x, y)))
    _, _, _ -> Error([])
  }
}

fn placement_keys() -> Attribute(Msg) {
  use ev <- event.on("keydown")
  let msg = case decode.run(ev, decode.at(["key"], decode.string)) {
    Ok("ArrowLeft") -> grid.Nudge(-12, 0)
    Ok("ArrowRight") -> grid.Nudge(12, 0)
    Ok("ArrowUp") -> grid.Nudge(0, -12)
    Ok("ArrowDown") -> grid.Nudge(0, 12)
    Ok("Escape") -> grid.Cancel
    _ -> grid.Tray
  }
  case msg {
    grid.Tray -> Error([])
    _ -> {
      event.prevent_default(ev)
      Ok(msg)
    }
  }
}

fn tray(model: Model, locked: Bool) -> Element(Msg) {
  let side = grid.active(model)
  let aiming = case model.selected {
    grid.Aim(_) -> True
    _ -> False
  }
  h.div([a.class("grid-dock")], [
    ui.board_tool(
      "Drag a node onto the field",
      color(side),
      locked || power.remaining(model.plan.net) == 0,
      aiming,
      grid.Tray,
      [
        pointer("pointerdown", None),
        pointer("pointermove", None),
        pointer("pointerup", None),
        event.on("pointercancel", fn(_) { Ok(grid.Cancel) }),
        placement_keys(),
      ],
      [
        h.span([a.class("block w-10 shrink-0")], [piece(side, "+", False)]),
        h.span([], [text("Node")]),
        h.span([a.class("text-xs text-zinc-300")], [text("1–2 energy")]),
      ],
    ),
  ])
}

fn field(model: Model, mini: Bool) -> Element(Msg) {
  let locked =
    grid.won(model.start) || model.confirming || model.plan.overload != None
  let board = model.plan.board
  let lines = traces(board)
  let tools = case mini {
    True -> []
    False -> list.map(lines, rating(model, _, locked))
  }
  let nodes =
    dict.values(board.nodes) |> list.map(terminal(model, _, mini, locked))
  let background = case mini || locked {
    True -> element.none()
    False ->
      case model.selected {
        grid.Aim(_) ->
          h.div(
            [
              a.class("absolute inset-0 cursor-crosshair"),
              pointer("click", None),
            ],
            [],
          )
        _ ->
          h.div([a.class("absolute inset-0"), event.on_click(grid.Cancel)], [])
      }
  }
  let surface =
    h.div(
      [
        a.class("grid-field"),
        case mini {
          True -> a.none()
          False -> a.id("grid-field")
        },
        a.role("group"),
        attr("aria-label", "Grid field"),
      ],
      [
        background,
        sketch(model, mini, lines),
        ..list.flatten([nodes, tools, [ghost(model)]])
      ],
    )
  case mini {
    True -> surface
    False -> h.div([a.class("grid-bench")], [tray(model, locked), surface])
  }
}

/// Illustrate a pair of developing networks without live controls.
pub fn feature() -> ui.GameCard(Msg) {
  let start = grid.init()
  let nodes = [
    grid.Node(2, Teal, Point(310, 252), 2),
    grid.Node(3, Teal, Point(397, 456), 0),
    grid.Node(4, Pink, Point(668, 464), 1),
    grid.Node(5, Pink, Point(574, 276), 0),
  ]
  let board =
    grid.Board(
      list.fold(nodes, start.start.nodes, fn(ns, n) { dict.insert(ns, n.id, n) }),
      [
        grid.Link(0, 2, 1),
        grid.Link(2, 3, 2),
        grid.Link(1, 4, 1),
        grid.Link(4, 5, 1),
      ],
      [],
    )
  let demo = grid.Model(..start, start: board, plan: grid.fresh(board, Teal))
  ui.GameCard(
    route: routes.Grid,
    title: "Grid",
    subtitle: "Power networks",
    players: "2 local players",
    detail: "Prototype",
    description: "Build generators, widen conduits and overload the opposing core.",
    link: "Play Grid →",
    preview: field(demo, True),
  )
}

fn state(enabled: Bool) -> ui.ButtonState {
  case enabled {
    True -> ui.ButtonStateNormal
    False -> ui.ButtonStateDisabled
  }
}

fn action(model: Model, label: String, msg: Msg) -> Element(Msg) {
  ui.button_on_click(
    label,
    color(grid.active(model)),
    ui.ButtonStateNormal,
    msg,
  )
}

fn hint(model: Model) -> String {
  case model.feedback, model.selected {
    message, _ if message != "" -> message
    _, grid.Aim(p) | _, grid.Pulling(_, p) ->
      case preview(model, p) {
        Ok(q) -> {
          let what = case q.junction, q.rating {
            True, _ -> "Build junction and line"
            _, 1 -> "Connect nodes"
            _, _ -> "Raise capacity to " <> num(q.rating)
          }
          what <> " · " <> num(q.cost) <> " energy"
        }
        Error(reason) -> reason
      }
    _, grid.Linking(_) ->
      "Select a node in range. Following an existing line doubles its capacity."
    _, grid.Focus(_) | _, grid.Wire(..) -> ""
    _, _ ->
      case model.plan.construction, power.remaining(model.plan.net) {
        [_, ..], 0 ->
          "Construction used this turn’s energy. End turn to continue."
        _, 0 -> "All energy used. End your turn to hand over."
        _, _ ->
          "Pull from your node to build. Pull along a conduit to upgrade it. Tap a node to manage it."
      }
  }
}

fn controls(model: Model) -> Element(Msg) {
  let side = grid.active(model)
  let won = grid.won(model.start)
  let total = grid.output(model, side)
  let left = power.remaining(model.plan.net)
  let normal = ui.ButtonStateNormal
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
    _, True -> #(name(side) <> " wins", "The opposing core is overloaded.", [
      action(model, "Play again", grid.Restart),
    ])
    _, _ -> #(name(side) <> "’s turn", hint(model), [
      ui.button_on_click(
        "Undo",
        ui.ColorNeutral,
        state(model.undo != []),
        grid.Undo,
      ),
      action(model, "End turn", grid.EndTurn),
    ])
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
          ui.status_badge("Turn " <> num(model.turn), ui.ColorNeutral),
        ),
        case model.confirming || won {
          True -> element.none()
          False ->
            h.div([a.class("space-y-1")], [
              ui.flex_between(
                h.span([a.class("text-sm")], [text("Energy available")]),
                h.span([a.class("font-mono " <> ink(side))], [
                  text(num(left) <> " / " <> num(total)),
                ]),
              ),
              h.div([a.class("h-1 bg-zinc-700")], [
                h.div(
                  [
                    a.class("h-full bg-current " <> ink(side)),
                    a.style([#("width", percent(left, total))]),
                  ],
                  [],
                ),
              ]),
            ])
        },
        case prompt {
          "" -> element.none()
          _ -> h.p([a.class("text-sm text-zinc-300")], [text(prompt)])
        },
      ],
    ),
    case model.selected {
      grid.Idle -> element.none()
      _ -> h.div([a.class("mt-3")], [inspector(model)])
    },
    h.div([a.class("mt-3 grid grid-flow-col auto-cols-fr gap-3")], buttons),
  ])
}

fn details(
  title: String,
  description: String,
  actions: List(Element(Msg)),
) -> Element(Msg) {
  h.div([a.class("space-y-2")], [
    ui.flex_between(
      h.h3([a.class("font-semibold")], [text(title)]),
      ui.close_button("Close selection", grid.Cancel),
    ),
    ui.help_text(description),
    case actions {
      [] -> element.none()
      _ -> h.div([a.class("flex flex-wrap gap-2 pt-1")], actions)
    },
  ])
}

fn work_status(p: grid.Project) -> String {
  let progress = num(p.total - p.left) <> " / " <> num(p.total) <> " energy"
  case p.left {
    0 -> progress <> " · Online next turn."
    _ -> progress <> " · Work continues on the builder’s next turn."
  }
}

fn node_actions(model: Model, id: Int) -> Element(Msg) {
  let board = model.plan.board
  let n = grid.node(board, id)
  let kind = case grid.core(id), n.level {
    True, _ -> "core"
    _, 0 -> "junction"
    _, _ -> "generator"
  }
  let upgrading = set.contains(model.plan.upgrades, id)
  let title =
    name(n.owner)
    <> " "
    <> kind
    <> case upgrading {
      True -> " · offline"
      False -> " · " <> num(n.level) <> " / turn"
    }
  let available = power.available(model.plan.net, id)
  case
    list.find(board.projects, fn(p) { p.junction && p.to == id }),
    n.owner == grid.active(model)
  {
    Ok(p), _ -> details("Building junction", work_status(p), [])
    _, False -> {
      let defense = grid.defense(model, id)
      let cost = defense + 1
      details(
        title,
        "Defense "
          <> num(defense)
          <> " · You can deliver "
          <> num(available)
          <> ".",
        [
          ui.button_on_click(
            "Overload · " <> num(cost),
            ui.ColorOrange,
            state(available >= cost),
            grid.Overload,
          ),
        ],
      )
    }
    _, True -> {
      let can = grid.can_upgrade(model, id)
      let fixed = grid.core(id) || n.level == grid.max_level
      let info = case upgrading, fixed, can {
        True, _, _ ->
          "No generation or relay this turn. Produces "
          <> num(n.level + 1)
          <> " next turn."
        _, True, _ -> "Fixed output. Can draw " <> num(available) <> " here."
        _, _, True -> "Upgrading stops generation and relay for this turn."
        _, _, False ->
          "The rest of the network must supply "
          <> num(n.level + 1)
          <> " while this node is offline."
      }
      let checkbox = case fixed {
        True -> element.none()
        False ->
          ui.form_checkbox(
            "Upgrade to "
              <> num(n.level + 1)
              <> " · "
              <> num(n.level + 1)
              <> " energy",
            "grid-upgrade",
            can || upgrading,
            upgrading,
            grid.CheckUpgrade,
          )
      }
      let connect = case !upgrading && available > 0 {
        True -> ui.quiet_action("Connect", "Connect", grid.BeginLink)
        False -> element.none()
      }
      details(title, info, [checkbox, connect])
    }
  }
}

fn wire_actions(model: Model, a: Int, b: Int) -> Element(Msg) {
  let board = model.plan.board
  let assert Ok(l) = grid.line(board, a, b)
  let flow = int.absolute_value(grid.current(model, l))
  let title = "Conduit · capacity " <> num(l.rating)
  case grid.project(board, a, b) {
    Ok(p) ->
      details(
        title <> " → " <> num(int.max(1, l.rating * 2)),
        work_status(p),
        [],
      )
    Error(_) -> {
      let buttons = case grid.redraw(model, a, b) {
        Ok(q) -> [action(model, "Upgrade · " <> num(q.cost), grid.Upgrade)]
        Error(_) -> []
      }
      details(
        title,
        "Flow this turn "
          <> num(flow)
          <> ". Pull between the endpoints to double capacity.",
        buttons,
      )
    }
  }
}

fn inspector(model: Model) -> Element(Msg) {
  case
    model.confirming || grid.won(model.start) || model.plan.overload != None,
    model.selected
  {
    True, _ -> element.none()
    _, grid.Focus(id) -> node_actions(model, id)
    _, grid.Linking(_) | _, grid.Aim(_) | _, grid.Pulling(..) ->
      ui.quiet_action("Cancel", "Cancel placement", grid.Cancel)
    _, grid.Wire(a, b) -> wire_actions(model, a, b)
    _, grid.Idle ->
      h.div([a.class("space-y-2")], [
        h.h3([a.class("font-semibold")], [text("Overload the opposing core")]),
        ui.help_text(
          "Connect to an enemy node and deliver more power than its network can supply.",
        ),
      ])
  }
}

fn rules(model: Model) -> Element(Msg) {
  let paragraphs = [
    "Take turns on this device. Each core makes 1 energy per turn. Unused energy disappears.",
    "Pull from a powered node. Release on open ground for a junction, or on another node to connect. The endpoint stops at the 240-unit range limit.",
    "One energy builds the junction and up to 160 units of line. Longer lines need 2. Unfinished work draws available power at the start of your turns. Orange lines show progress. Completed work goes online next turn.",
    "Pull between the same endpoints again to double capacity from 1 to 2, 4, 8 and beyond. Each extra lane takes work. The old capacity stays active during construction. Separate paths add capacity. Crossing lines stay separate.",
    "Tap a node and check Upgrade. Level 0 relays power. Levels 1–5 generate that much per turn. The rest of the network must supply the new level while the node is offline. Uncheck to cancel. × closes the selection.",
    "Either side can attack over a connecting line. Select the enemy node and deliver more than its network can supply there. A capture cuts its old lines and resets it to level 0. Take the enemy core to win.",
    "The Node tool chooses the nearest powered source. Press Enter, move with arrows, then press Enter again. Use Connect for an existing destination. Undo reverses your last action. Refresh starts a new match.",
  ]

  ui.disclosure(
    "How to play",
    ui.Plain("game-rules"),
    model.rules_open,
    grid.ToggleRules,
    [
      h.div(
        [a.class("mt-3 space-y-3 text-sm text-zinc-300 leading-relaxed")],
        list.map(paragraphs, fn(t) { h.p([], [text(t)]) }),
      ),
    ],
  )
}

fn network(model: Model, side: Side) -> Element(Msg) {
  ui.participant(
    piece(side, "", True),
    name(side),
    name(side) <> " generation",
    grid.active(model) == side,
    Some(num(grid.output(model, side)) <> " / turn"),
  )
}

/// Local pass-and-play with the same model for all input methods.
pub fn view(model: Model) -> Element(Msg) {
  h.div([], [
    ui.context_heading(
      "Games",
      routes.Games,
      "Grid",
      "grid-title",
      h.div([a.class("flex items-center gap-3 sm:gap-6")], [
        network(model, Teal),
        network(model, Pink),
      ]),
    ),
    h.div([a.class("game-play")], [
      field(model, False),
      h.aside([a.class("space-y-5 min-w-0")], [
        h.div([a.class("grid-actions space-y-5")], [
          controls(model),
          case model.selected {
            grid.Idle -> inspector(model)
            _ -> element.none()
          },
        ]),
        rules(model),
        case model.confirming || grid.won(model.start) {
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
