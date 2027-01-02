//// Free placement on a single responsive field, shared by touch, pointer
//// and keyboard. SVG draws construction and current. Native buttons select devices.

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
import gleam/string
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

// Energy is measured in hundredths. Keep whole output and capacities short.
/// Format hundredths of an energy unit on either board.
pub fn energy(amount: Int) -> String {
  let whole = num(amount / grid.unit)
  case amount % grid.unit {
    0 -> whole
    n if n < 10 -> whole <> ".0" <> num(n)
    n if n % 10 == 0 -> whole <> "." <> num(n / 10)
    n -> whole <> "." <> num(n)
  }
}

fn percent(i: Int, size: Int) -> String {
  float.to_string(int.to_float(i * 100) /. int.to_float(int.max(size, 1)))
  <> "%"
}

fn position(p: Point) -> Attribute(msg) {
  a.style([
    #("left", percent(p.x, grid.width)),
    #("top", percent(p.y, grid.height)),
  ])
}

/// Round and octagonal terminals distinguish the players. A double
/// outline marks the core. The gold arc is the fraction of a full capacitor.
pub fn piece(side: Side, level: String, core: Bool, charge: Int) -> Element(msg) {
  let chars = string.length(level)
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
      case charge > 0 && !core {
        False -> element.none()
        True ->
          svg.circle([
            attr("cx", "50"),
            attr("cy", "50"),
            attr("r", "44"),
            attr("transform", "rotate(-90 50 50)"),
            attr("pathLength", num(grid.storage_limit)),
            attr(
              "stroke-dasharray",
              num(charge) <> " " <> num(grid.storage_limit),
            ),
            attr("stroke-linecap", "round"),
            attr("stroke-width", "5"),
            a.class("stroke-amber-300"),
            a.style([#("filter", "drop-shadow(0 0 3px #fbbf24)")]),
          ])
      },
      svg.text(
        [
          attr("x", "50"),
          attr("y", "52"),
          attr("text-anchor", "middle"),
          attr("dominant-baseline", "middle"),
          attr("font-size", case chars {
            n if n >= 3 -> "31"
            _ -> "39"
          }),
          case chars >= 4 {
            True -> attr("textLength", "61")
            False -> a.none()
          },
          attr("lengthAdjust", "spacingAndGlyphs"),
          a.class("font-mono font-semibold fill-zinc-100"),
        ],
        level,
      ),
    ],
  )
}

/// The catalog and the live board share the same layer selector.
pub fn layers(
  layer: grid.Layer,
  change: fn(grid.Layer) -> msg,
) -> List(#(String, Bool, msg)) {
  [
    #("Available", layer == grid.Available, change(grid.Available)),
    #("Flow", layer == grid.Flow, change(grid.Flow)),
    #("Conduits", layer == grid.Conduits, change(grid.Conduits)),
  ]
}

fn legend(model: Model) -> Element(Msg) {
  let side = grid.active(model)
  let other = case side {
    Teal -> Pink
    Pink -> Teal
  }
  let #(left, right) = case model.layer {
    grid.Available -> #("can spend here", "can defend here")
    grid.Flow -> #("flow / capacity", "flow / capacity")
    grid.Conduits -> #("line capacity", "line capacity")
  }
  h.div([a.class("flex justify-between gap-1 text-xs sm:text-sm")], [
    h.span([a.class(ink(side))], [text(name(side) <> " " <> left)]),
    h.span([a.class(ink(other))], [text(name(other) <> " " <> right)]),
  ])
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

// Conduits must stay straight so visible crossings match the rules.
// Move the button along the segment, leaving nodes and crossings clear.
type Trace {
  Trace(link: grid.Link, center: Point, projected: Int, limited: Bool)
}

fn traces(model: Model, route: Option(grid.Delivery)) -> List(Trace) {
  let board = model.plan.board
  let nodes = dict.values(board.nodes)
  let crosses = model.plan.supply.crossings
  use placed, l <- list.fold_right(board.links, [])
  let a = grid.node(board, l.a).at
  let b = grid.node(board, l.b).at
  let at = fn(p) {
    Point(a.x + { b.x - a.x } * p / 100, a.y + { b.y - a.y } * p / 100)
  }
  let options = list.map([50, 35, 65, 25, 75, 15, 85, 10, 90], at)
  let clear =
    list.find(options, fn(p) {
      !list.any(nodes, fn(n) { grid.distance2(p, n.at) < 52 * 52 })
      && !list.any(crosses, fn(c) { grid.distance2(p, c.at) < 60 * 60 })
      && !list.any(placed, fn(t: Trace) {
        grid.distance2(p, t.center) < 52 * 52
      })
    })
  let center = case clear {
    Ok(p) -> p
    Error(_) -> at(50)
  }
  let #(projected, limited) = case route {
    Some(d) -> #(grid.routed(model, d, l), grid.bottleneck(model, d, l))
    None -> #(0, False)
  }
  [Trace(l, center, projected, limited), ..placed]
}

fn wire(model: Model, trace: Trace) -> Element(Msg) {
  let l = trace.link
  let board = model.plan.board
  let a = grid.node(board, l.a)
  let b = grid.node(board, l.b)
  let cap = grid.capacity(model, l)
  let flow = grid.current(model, l)
  let motion = case trace.projected {
    0 -> flow
    _ -> trace.projected
  }
  let d = case motion < 0 {
    True -> path(b.at, a.at)
    False -> path(a.at, b.at)
  }
  let selected = model.selected == grid.Wire(l.a, l.b)
  let color = case
    selected,
    trace.limited,
    a.owner == b.owner,
    grid.paused(board, l)
  {
    True, _, _, _ -> "text-zinc-100"
    _, _, _, True -> "text-zinc-500"
    _, True, _, _ -> "text-orange-300"
    _, _, False, _ -> "text-violet-300"
    _, _, True, _ -> ink(a.owner)
  }

  let progress = case grid.project(board, l.a, l.b) {
    Error(_) -> element.none()
    Ok(p) -> {
      let done = grid.progress(p)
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
      attr("stroke-width", num(int.min(cap / grid.unit + 3, 10))),
      attr("opacity", case cap, motion {
        0, _ -> ".5"
        _, 0 -> ".72"
        _, _ -> "1"
      }),
      attr("stroke-dasharray", case cap {
        0 -> "6 7"
        _ -> "none"
      }),
    ]),
    progress,
    case motion {
      0 -> element.none()
      _ ->
        svg.path([
          attr("d", d),
          attr("stroke-width", "7"),
          a.class("grid-flow stroke-zinc-50"),
          attr("opacity", case trace.projected {
            0 -> ".9"
            _ -> ".62"
          }),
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
          svg.g([], [
            svg.path([
              attr("d", path(grid.node(model.start, q.from).at, q.at)),
              attr("stroke-dasharray", "10 8"),
              attr("stroke-width", "4"),
              attr("stroke", "currentColor"),
              a.class(ink(grid.active(model))),
            ]),
            ..list.map(grid.crossings_ahead(model, q), fn(at) {
              svg.g(
                [
                  attr(
                    "transform",
                    "translate(" <> num(at.x) <> " " <> num(at.y) <> ")",
                  ),
                ],
                [
                  svg.circle([
                    attr("r", "23"),
                    a.class("fill-zinc-950 stroke-orange-300"),
                    attr("stroke-width", "3"),
                  ]),
                  svg.path([
                    attr("d", "M-10 -10L10 10M10 -10L-10 10"),
                    attr("stroke-width", "6"),
                    a.class("stroke-orange-300"),
                  ]),
                ],
              )
            })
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
  let role = case grid.core(n.id) {
    True -> "core"
    False -> "junction"
  }
  let upgrading = grid.core(n.id) && grid.offline(model, n.owner)
  let building = grid.pending(model.plan.board, n.id)
  let local = grid.available(model, n.id)
  let value = case model.layer, upgrading, building {
    _, True, _ -> "Ⅱ"
    _, _, True -> "…"
    grid.Available, _, _ -> energy(local)
    _, _, _ -> ""
  }
  let title =
    name(n.owner)
    <> " "
    <> role
    <> " "
    <> num(n.id + 1)
    <> case upgrading, building, grid.core(n.id) {
      True, _, _ -> " · offline"
      _, True, _ -> " · building"
      _, _, True ->
        " · "
        <> energy(grid.production(n.level))
        <> case model.live {
          None -> " per turn"
          Some(_) -> " per 5s"
        }
      _, _, _ -> ""
    }
    <> case building, n.owner == grid.active(model) {
      True, _ -> ""
      _, True -> " · " <> energy(local) <> " available here"
      _, False -> " · " <> energy(local) <> " defense"
    }
    <> case grid.core(n.id) || building {
      True -> ""
      False -> " · " <> energy(grid.stored(model, n.id)) <> " of 2 stored"
    }
  let token = piece(n.owner, value, grid.core(n.id), grid.stored(model, n.id))

  let drag = case !mini && !locked {
    True -> [
      pointer("pointerdown", Some(n.id)),
      pointer("pointermove", Some(n.id)),
      pointer("pointerup", Some(n.id)),
      event.on("pointercancel", fn(_) { Ok(grid.Cancel) }),
    ]
    False -> []
  }

  pin(n.at, False, case mini {
    True -> token
    False ->
      ui.board_cell(
        title,
        here,
        locked,
        grid.Pick(n.id),
        grid.online(model, n.id),
        drag,
        h.span(
          [
            a.classes([
              #("block w-full", True),
              #("opacity-60", upgrading || building),
              #("rounded-full ring-1 ring-orange-300", upgrading || building),
            ]),
          ],
          [token],
        ),
      )
  })
}

fn rating(model: Model, trace: Trace, locked: Bool) -> Element(Msg) {
  let l = trace.link
  let board = model.plan.board
  let selected = model.selected == grid.Wire(l.a, l.b)
  let cap = grid.capacity(model, l)
  let paused = grid.paused(board, l)
  let #(mark, suffix) = case grid.project(board, l.a, l.b) {
    Ok(p) -> {
      let progress = num(grid.progress(p)) <> "%"
      let mark = case p.left {
        0 -> "✓"
        _ -> progress
      }
      #(mark, " · building " <> progress)
    }
    Error(_) ->
      case paused {
        True -> #("Ⅱ", " · switched off")
        False -> #(energy(cap), " · " <> energy(cap) <> " usable")
      }
  }
  let flowing = model.layer == grid.Flow && l.rating > 0 && !paused
  let flow =
    energy(int.absolute_value(grid.current(model, l))) <> "/" <> energy(cap)
  let value = case flowing {
    True -> flow
    False -> mark
  }
  let label =
    "Conduit "
    <> num(l.a + 1)
    <> "–"
    <> num(l.b + 1)
    <> " · capacity "
    <> num(l.rating)
    <> suffix
    <> case flowing {
      True -> " · flow " <> flow
      False -> ""
    }
  let color = case
    grid.owner(board, l),
    trace.limited || cap != l.rating * grid.unit
  {
    _, True -> "text-orange-300"
    Some(side), _ -> ink(side)
    None, _ -> "text-violet-300"
  }
  let show =
    model.layer == grid.Conduits
    || flowing
    || l.rating == 0
    || paused
    || selected
    || trace.limited
    || grid.project(board, l.a, l.b) != Error(Nil)
  let badge = case show {
    True ->
      h.span(
        [
          a.class(
            "absolute left-1/2 -translate-x-1/2 whitespace-nowrap bg-zinc-900 ring-1 ring-zinc-600 px-1 text-[max(11px,1.8cqw)] font-mono leading-tight "
            <> color,
          ),
        ],
        [text(value)],
      )
    False ->
      h.span(
        [
          a.class(
            "w-[max(5px,1cqw)] aspect-square rounded-full bg-current ring-1 ring-zinc-950 "
            <> color,
          ),
        ],
        [],
      )
  }
  pin(
    trace.center,
    True,
    ui.board_cell(
      label,
      selected,
      locked,
      grid.PickLink(l.a, l.b),
      False,
      [],
      badge,
    ),
  )
}

fn crossing(
  model: Model,
  c: grid.Crossing,
  index: Int,
  locked: Bool,
) -> Element(Msg) {
  let #(tone, label) = case c.live {
    True -> #(
      "text-orange-300 border-orange-300",
      "1 energy cancelled on each side",
    )
    False -> #("text-zinc-400 border-zinc-500", "no cancellation")
  }
  pin(
    c.at,
    True,
    ui.board_cell(
      "Crossing " <> num(index + 1) <> " · " <> label,
      model.selected == grid.Clash(index),
      locked,
      grid.InspectClash(index),
      False,
      [],
      h.span(
        [
          a.class(
            "grid place-items-center w-[max(18px,4.2cqw)] aspect-square rounded-full bg-zinc-950 border text-[max(15px,3cqw)] font-bold leading-none "
            <> tone,
          ),
        ],
        [text("×")],
      ),
    ),
  )
}

fn estimate(model: Model, q: grid.Proposal) -> String {
  case model.live {
    None -> duration(grid.turns(model, q))
    Some(_) -> {
      let rate = int.max(1, grid.build_power(model, q.from))
      "≈" <> num(int.max(1, { q.cost * 5 + rate - 1 } / rate)) <> "s"
    }
  }
}

fn duration(turns: Int) -> String {
  case turns {
    0 -> "Needs supply"
    1 -> "1 turn"
    _ -> num(turns) <> " turns"
  }
}

fn ghost(model: Model) -> Element(Msg) {
  case model.selected {
    grid.Aim(p) | grid.Pulling(_, p) -> {
      let #(at, valid, junction, cost) = case preview(model, p) {
        Ok(q) -> #(
          q.at,
          True,
          q.junction,
          energy(q.cost) <> " · " <> estimate(model, q),
        )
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
            True -> piece(grid.active(model), "0", False, 0)
            False -> element.none()
          },
          case valid {
            True ->
              h.span(
                [
                  a.classes([
                    #(
                      "absolute text-xs whitespace-nowrap bg-zinc-900 text-zinc-100 px-1.5 py-0.5",
                      True,
                    ),
                    #("left-0", at.x < 185),
                    #("right-0", at.x > grid.width - 185),
                    #(
                      "left-1/2 -translate-x-1/2",
                      at.x >= 185 && at.x <= grid.width - 185,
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
      locked || grid.feeders(model) == [],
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
        h.span([a.class("block w-10 shrink-0")], [piece(side, "+", False, 0)]),
        h.span([], [text("Junction")]),
        h.span([a.class("text-xs text-zinc-300")], [text("Drag to build")]),
      ],
    ),
  ])
}

/// The same accessible board handles local turns, live play and spectating.
pub fn field(model: Model, mini: Bool) -> Element(Msg) {
  let locked = case model.live {
    Some(data) -> data.locked || model.confirming
    None ->
      grid.won(model.start) || model.confirming || model.plan.overload != None
  }
  let board = model.plan.board
  let route = case model.selected, locked || model.layer == grid.Flow {
    grid.Focus(id), False ->
      case grid.pending(board, id) || grid.offline(model, grid.active(model)) {
        False -> Some(grid.delivery(model, id))
        True -> None
      }
    _, _ -> None
  }
  let lines = traces(model, route)
  let tools = case mini {
    True -> []
    False ->
      list.append(
        list.map(lines, rating(model, _, locked)),
        list.index_map(model.plan.supply.crossings, fn(c, i) {
          crossing(model, c, i, locked)
        }),
      )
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
        case model.live {
          Some(_) ->
            h.canvas([
              a.id("grid-motion"),
              a.class("pointer-events-none absolute inset-0 w-full h-full"),
              attr("aria-hidden", "true"),
            ])
          None -> element.none()
        },
        ..list.flatten([nodes, tools, [ghost(model)]])
      ],
    )
  case mini {
    True -> surface
    False ->
      h.div([a.class("grid-bench")], [
        h.div([a.class("grid-layers")], [
          ui.choice_strip("Map numbers", layers(model.layer, grid.ShowLayer)),
        ]),
        tray(model, locked),
        surface,
        h.div([a.class("grid-legend")], [legend(model)]),
      ])
  }
}

/// Illustrate a pair of developing networks without live controls.
pub fn feature() -> ui.GameCard(Msg) {
  let start = grid.init()
  let nodes = [
    grid.Node(2, Teal, Point(310, 252), 0),
    grid.Node(3, Teal, Point(397, 456), 0),
    grid.Node(4, Pink, Point(668, 464), 0),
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
      set.new(),
      set.new(),
      dict.from_list([#(2, 200), #(3, 75), #(4, 140)]),
    )
  let demo = grid.Model(..start, start: board, plan: grid.fresh(board, Teal))
  ui.GameCard(
    route: routes.Grid,
    title: "Grid",
    subtitle: "Power networks",
    players: "1–2 players",
    detail: "Real time",
    description: "Build a power network and overload a rival core against the computer or a friend.",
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

fn clash_count(model: Model) -> Int {
  model.plan.supply.crossings |> list.filter(fn(c) { c.live }) |> list.length
}

/// Explain the active drag, including cost and predicted crossings.
pub fn hint(model: Model) -> String {
  case model.feedback, model.selected {
    message, _ if message != "" -> message
    _, grid.Aim(p) | _, grid.Pulling(_, p) ->
      case preview(model, p) {
        Ok(q) -> {
          let what = case q.junction, q.rating {
            True, _ -> "Junction"
            _, 1 -> "Connect"
            _, _ -> "Capacity " <> num(q.rating)
          }
          let sites = list.length(grid.crossings_ahead(model, q))
          let warning = case sites {
            0 -> ""
            1 -> " · 1 opposing crossing"
            n -> " · " <> num(n) <> " opposing crossings"
          }
          what
          <> " · "
          <> energy(q.cost)
          <> " energy · "
          <> estimate(model, q)
          <> " · "
          <> energy(grid.build_power(model, q.from))
          <> " before sharing"
          <> warning
        }
        Error(reason) -> reason
      }
    _, grid.Linking(id) ->
      case grid.core(id) {
        True ->
          "Select a friendly junction. Trace the same path to double capacity."
        False ->
          "Select another node. Connecting to an opponent creates an attack line."
      }
    _, grid.Focus(_) | _, grid.Wire(..) | _, grid.Clash(_) -> ""
    _, _ ->
      case grid.offline(model, grid.active(model)) {
        True ->
          "Core upgrading. Work pauses. Each junction defends with its own charge."
        False ->
          case
            grid.offline(model, grid.Teal) || grid.offline(model, grid.Pink)
          {
            True ->
              "Enemy core offline. Only stored charge defends its junctions. Deliver 5 to win."
            False ->
              case
                grid.feeders(model),
                power.remaining(model.plan.net),
                model.plan.orders
              {
                [], _, _ ->
                  "No power. Tap × to check a crossing or switch off your line."
                _, 0, [_, ..] ->
                  "All power assigned. Add a build to share it, or end your turn."
                _, _, _ ->
                  "Pull to build. Tap the core to upgrade. Gold rings show stored energy."
              }
          }
      }
  }
}

fn discharged(model: Model) -> Int {
  let board = model.plan.board
  use amount, id, start <- dict.fold(board.charge, 0)
  amount + start - grid.stored(model, id)
}

fn storage_meter(model: Model) -> Element(Msg) {
  let forecast = grid.next_charge(model)
  let current =
    dict.fold(forecast, 0, fn(amount, id, _) { amount + grid.stored(model, id) })
  let added = int.sum(dict.values(forecast)) - current
  let used = discharged(model)
  case dict.size(forecast) {
    0 -> element.none()
    count -> {
      let label = case used, added {
        n, _ if n > 0 -> "Stored · " <> energy(n) <> " used"
        _, n if n > 0 -> "Stored · +" <> energy(n) <> " at end"
        _, _ -> "Stored"
      }
      ui.flex_between(
        h.span([a.class("text-sm text-amber-300")], [text(label)]),
        h.span([a.class("font-mono text-amber-300")], [
          text(energy(current) <> " / " <> energy(count * grid.storage_limit)),
        ]),
      )
    }
  }
}

fn spending(model: Model) -> Element(Msg) {
  let cancelled = clash_count(model)
  let spent =
    grid.output(model, grid.active(model))
    - power.unspent(model.plan.net)
    + discharged(model)
    - cancelled
    * grid.unit
  case cancelled, spent {
    0, 0 -> element.none()
    0, _ -> ui.help_text(energy(spent) <> " spent this turn")
    n, 0 -> ui.help_text(num(n) <> " cancelled at crossings")
    n, _ ->
      ui.help_text(
        num(n) <> " cancelled at crossings · " <> energy(spent) <> " spent",
      )
  }
}

fn controls(model: Model) -> Element(Msg) {
  let side = grid.active(model)
  let won = grid.won(model.start)
  let total = grid.output(model, side)
  let left = power.unspent(model.plan.net)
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
        a.class("space-y-2"),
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
                h.span([a.class("text-sm")], [
                  text(case total {
                    0 -> "Core offline"
                    _ -> "Core remaining"
                  }),
                ]),
                h.span([a.class("font-mono " <> ink(side))], [
                  text(case total {
                    0 -> "0 this turn"
                    _ -> energy(left) <> " / " <> energy(total)
                  }),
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
              storage_meter(model),
              spending(model),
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
      _ -> h.div([a.class("mt-1")], [inspector(model)])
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
    selected_heading(title),
    ui.help_text(description),
    case actions {
      [] -> element.none()
      _ -> h.div([a.class("flex flex-wrap gap-2 pt-1")], actions)
    },
  ])
}

fn work_status(model: Model, p: grid.Project) -> String {
  let progress =
    energy(p.total - p.left) <> " of " <> energy(p.total) <> " energy"
  let status = case p.left {
    0 -> "Online next turn."
    _ ->
      case grid.node(model.plan.board, p.from).owner == grid.active(model) {
        False -> energy(p.left) <> " left to build."
        True ->
          case grid.assigned(model, p) {
            0 -> "Waiting for power."
            amount -> energy(amount) <> " assigned this turn."
          }
      }
  }
  progress <> " · " <> status
}

fn selected_heading(title: String) -> Element(Msg) {
  ui.flex_between(
    h.h3([a.class("font-semibold")], [text(title)]),
    ui.close_button("Close selection", grid.Cancel),
  )
}

fn comparison(
  side: Side,
  label: String,
  amount: Int,
  maximum: Int,
) -> Element(Msg) {
  h.div([a.class("space-y-1 text-sm " <> ink(side))], [
    ui.flex_between(
      h.span([], [text(label)]),
      h.strong([a.class("font-mono")], [text(energy(amount))]),
    ),
    h.div([a.class("h-1 bg-zinc-700")], [
      h.div(
        [
          a.class("h-full bg-current"),
          a.style([#("width", percent(amount, maximum))]),
        ],
        [],
      ),
    ]),
  ])
}

fn target_actions(model: Model, n: grid.Node, title: String) -> Element(Msg) {
  let defense = grid.defense(model, n.id)
  let cost = defense + grid.unit
  let d = grid.delivery(model, n.id)
  let short = cost - d.amount
  let reached = d.amount
  let maximum = int.max(cost, reached)
  let limited = list.any(model.start.links, grid.bottleneck(model, d, _))
  let core_flow = power.unspent(model.plan.net) - power.unspent(d.net)
  let reason = case short, limited, reached {
    s, _, _ if s <= 0 && cost > core_flow ->
      "Uses "
      <> energy(cost - core_flow)
      <> " stored. Overload and end your turn."
    s, _, _ if s <= 0 -> "Enough power. Overload and end your turn to capture."
    _, True, _ -> "Widen an orange line or add a route."
    _, _, 0 -> "Connect a powered junction to this target."
    _, _, _ -> "Save power to charge your junctions or upgrade your core."
  }
  let gap = case short > 0 {
    True ->
      "Need " <> energy(cost) <> " to capture. " <> energy(short) <> " short. "
    False -> ""
  }
  h.div([a.class("space-y-2")], [
    selected_heading(title),
    comparison(grid.active(model), "You can deliver", reached, maximum),
    case grid.core(n.id) {
      True -> comparison(n.owner, "Core overload threshold", cost, maximum)
      False ->
        comparison(n.owner, name(n.owner) <> " defense", defense, maximum)
    },
    h.p([a.class("text-sm text-zinc-300")], [
      h.strong([a.class("text-zinc-100")], [text(gap)]),
      text(reason),
    ]),
    case short > 0 {
      True -> element.none()
      False ->
        ui.button_on_click(
          "Overload · " <> energy(cost),
          ui.ColorOrange,
          ui.ButtonStateNormal,
          grid.Overload,
        )
    },
  ])
}

fn node_actions(model: Model, id: Int) -> Element(Msg) {
  let board = model.plan.board
  let n = grid.node(board, id)
  let core = grid.core(id)
  let upgrading = core && grid.offline(model, n.owner)
  let local = energy(grid.available(model, id)) <> " available here."
  let title =
    name(n.owner)
    <> case core, upgrading {
      True, True -> " core · offline"
      True, False -> " core · " <> energy(grid.production(n.level)) <> " / turn"
      _, _ -> " junction · " <> energy(grid.stored(model, id)) <> " / 2 stored"
    }
  let connect = case grid.build_power(model, id) > 0 {
    True -> ui.quiet_action("Connect", "Connect", grid.BeginLink)
    False -> element.none()
  }
  case
    list.find(board.projects, fn(p) { p.junction && p.to == id }),
    n.owner == grid.active(model),
    core
  {
    Ok(p), _, _ -> details("Building junction", work_status(model, p), [])
    _, False, _ -> target_actions(model, n, title)
    _, True, False -> {
      let tip = case
        grid.offline(model, n.owner),
        dict.get(grid.next_charge(model), id)
      {
        True, _ -> " Stored energy defends this junction during the blackout."
        _, Ok(next) ->
          case next - grid.stored(model, id) {
            gain if gain > 0 ->
              " Gains " <> energy(gain) <> " charge at end of turn."
            _ ->
              case grid.build_power(model, id) > 0 {
                True -> " Pull to build or attack."
                False -> " No power reaches this junction."
              }
          }
        _, _ -> ""
      }
      details(title, local <> tip, [connect])
    }
    _, True, True if n.level == grid.max_level ->
      details(title, local <> " Maximum level.", [connect])
    _, True, True -> {
      let can = grid.can_upgrade(model, id)
      let need = n.level - grid.connected(model)
      let info = case upgrading, grid.before_orders(model), need {
        True, _, _ ->
          "Work pauses. Each junction defends with its own charge until your next turn."
        _, False, _ ->
          "Upgrade before building. Undo your new orders to upgrade."
        _, _, 1 -> local <> " Connect 1 more junction to upgrade."
        _, _, n if n > 1 ->
          local <> " Connect " <> num(n) <> " more junctions to upgrade."
        _, _, _ ->
          "Upgrading costs this turn. Only stored charge will defend your junctions."
      }
      let checkbox =
        ui.form_checkbox(
          "Upgrade to " <> energy(grid.production(n.level + 1)) <> " / turn",
          "grid-upgrade",
          can || upgrading,
          upgrading,
          grid.CheckUpgrade,
        )
      details(title, info, [checkbox, connect])
    }
  }
}

fn switch(model: Model, l: grid.Link) -> Element(Msg) {
  let board = model.plan.board
  let off = grid.paused(board, l)
  case
    grid.owner(board, l) == Some(grid.active(model)) && l.rating > 0,
    grid.can_switch(model, l)
  {
    False, _ -> element.none()
    True, False -> ui.help_text("Switch lines before giving orders.")
    True, True ->
      ui.button_on_click(
        case off {
          True -> "Switch on"
          False -> "Switch off"
        },
        ui.ColorNeutral,
        ui.ButtonStateNormal,
        grid.ToggleLine(l.a, l.b),
      )
  }
}

fn crossing_actions(model: Model, index: Int) -> Element(Msg) {
  let assert Ok(c) = list.first(list.drop(model.plan.supply.crossings, index))
  let l = grid.crossing_line(c, grid.active(model))
  let label = case c.live {
    True -> "1 energy cancelled per side"
    False -> "Crossing inactive"
  }
  let explanation = case c.live {
    True -> "The two currents cancel. Both lines lose 1 capacity."
    False -> "Both lines need power and a free lane to cancel."
  }
  let capacity = fn(l) {
    energy(grid.capacity(model, l)) <> " / " <> num(l.rating)
  }
  details(
    label,
    explanation
      <> " Teal "
      <> capacity(c.teal)
      <> " · Pink "
      <> capacity(c.pink)
      <> " usable.",
    [switch(model, l)],
  )
}

fn wire_actions(model: Model, a: Int, b: Int) -> Element(Msg) {
  let board = model.plan.board
  let assert Ok(l) = grid.line(board, a, b)
  let flow = int.absolute_value(grid.current(model, l))
  let usable = grid.capacity(model, l)
  let title = "Conduit · capacity " <> num(l.rating)
  case grid.project(board, a, b) {
    Ok(p) ->
      details(
        title <> " → " <> num(int.max(1, l.rating * 2)),
        work_status(model, p),
        [switch(model, l)],
      )
    Error(_) -> {
      let upgrade = case grid.redraw(model, a, b) {
        Ok(q) -> action(model, "Upgrade · " <> energy(q.cost), grid.Upgrade)
        Error(_) -> element.none()
      }
      let info = case grid.paused(board, l), usable < l.rating * grid.unit {
        True, _ -> "Switched off. Power cannot cross this line."
        _, True ->
          energy(l.rating * grid.unit - usable)
          <> " cancelled at crossings. "
          <> energy(usable - flow)
          <> " remaining."
        _, _ ->
          energy(flow)
          <> " flowing · "
          <> energy(usable - flow)
          <> " remaining."
      }
      details(title, info, [upgrade, switch(model, l)])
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
    _, grid.Clash(index) -> crossing_actions(model, index)

    _, grid.Wire(a, b) -> wire_actions(model, a, b)
    _, grid.Idle ->
      h.div([a.class("space-y-2")], [
        h.h3([a.class("font-semibold")], [text("Overload the opposing core")]),
        ui.help_text(
          "Deliver 5 in one turn. A starting core can win with 4 fresh energy and 1 stored.",
        ),
      ])
  }
}

fn rules(model: Model) -> Element(Msg) {
  let paragraphs = [
    "Take turns on this device. Win by delivering 5 energy to the opposing core in one turn, even while it is offline. Start attacks from junctions.",
    "Your core makes 4 each turn. At end of turn, spare power flows equally to completed junctions over unused lanes. Each gold ring holds up to 2. Any surplus expires.",
    "Builds and attacks draw from the core first. Stored energy automatically covers shortfalls where conduits can carry it. Charge can reach a distant site, but only the core can fill a capacitor. A captured junction loses its charge.",
    "Tap the core before building to upgrade to 8, 12, 16 or 20. Each step needs one more connected junction. Upgrading takes the whole turn. Work pauses and each junction defends with its own charge until the core restarts on your next turn. Uncheck to cancel. × closes the selection.",
    "Pull a node to open ground to build anywhere. A junction costs 1 plus 0.01 per map unit of conduit. The preview estimates turns using current routes. Finished work activates when you end your turn.",
    "All your builds share power equally where it can reach them. Spare power goes to the others. For a sequence, finish one before starting the next. Orange shows progress. Tap a build to see its share.",
    "Each conduit carries 1. Retrace the path to double capacity to 2, 4, 8 and beyond. Each extra lane costs the length of the route. Lines keep their old capacity during upgrades.",
    "Available shows local spending power and enemy defense. Tap a node to preview routes. Orange numbers mark bottlenecks. Flow shows actual use / usable capacity. Conduits shows capacity alone.",
    "At an orange × each side loses 1 energy and 1 capacity. Only powered opposing supply lines can cancel. Tap × to inspect or switch off your line before giving orders. Gray crossings are inactive.",
    "Pull from a junction to an enemy node to build a violet attack line. These lines ignore crossings. Deliver 1 above a junction’s defense to capture it and cut its old supply lines. A core can never fire back along a violet line.",
    "The Junction tool uses the nearest powered source. Press Enter, move with arrows, then press Enter again. Use Connect for an existing destination. Undo reverses your last action. Refresh starts a new match.",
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
    piece(side, "", True, 0),
    name(side),
    name(side) <> " generation",
    grid.active(model) == side,
    Some(case grid.offline(model, side) {
      True -> "Offline"
      False -> energy(grid.output(model, side)) <> " / turn"
    }),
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
