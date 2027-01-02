//// Free placement on a single responsive field, shared by touch, pointer
//// and keyboard. SVG draws construction and current. Native buttons select devices.

import games/grid.{
  type Model, type Msg, type Point, type Side, Pink, Point, Teal,
}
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

/// Shared glyphs for the field, radial actions and component catalog.
pub fn device_icon(kind: grid.Device) -> Element(msg) {
  h.svg(
    [
      attr("aria-hidden", "true"),
      attr("viewBox", "0 0 24 24"),
      a.class("block w-full max-w-6 aspect-square"),
      attr("fill", "none"),
      attr("stroke", "currentColor"),
      attr("stroke-width", "2"),
      attr("stroke-linejoin", "round"),
      attr("stroke-linecap", "round"),
    ],
    [
      svg.path([
        attr("d", case kind {
          grid.Shooter ->
            "M12 5a7 7 0 1 1 0 14a7 7 0 1 1 0-14M12 2v5M12 17v5M2 12h5M17 12h5M12 12h.1"
          grid.Shield ->
            "M12 2 21 6v5c0 5-4 9-9 11-5-2-9-6-9-11V6ZM8 12l3 3 5-6"
        }),
      ]),
    ],
  )
}

fn device_name(kind: grid.Device) -> String {
  case kind {
    grid.Shooter -> "Shooter"
    grid.Shield -> "Shield"
  }
}

fn lane(n: grid.Node, selected: Bool) {
  let dir = grid.forward(n.owner)
  let end = n.at.x + dir * grid.shooter_range
  let corner = Point(n.at.x, n.at.y - grid.half_lane)
  let tip = n.at.x + dir * 73
  svg.g([a.class("stroke-orange-300"), attr("stroke-width", "3")], [
    svg.path([
      attr(
        "d",
        path(corner, Point(end, corner.y))
          <> "v"
          <> num(grid.half_lane * 2)
          <> "H"
          <> num(n.at.x)
          <> "Z",
      ),
      a.class("fill-orange-300"),
      attr("stroke-dasharray", "10 9"),
      attr("stroke-opacity", case selected {
        True -> ".8"
        False -> ".26"
      }),
      attr("fill-opacity", case selected {
        True -> ".09"
        False -> ".025"
      }),
    ]),
    svg.path([
      attr(
        "d",
        path(Point(tip - dir * 14, n.at.y - 15), Point(tip, n.at.y))
          <> "l"
          <> num(-14 * dir)
          <> " 15",
      ),
      attr("fill", "none"),
      attr("stroke-width", "6"),
      attr("stroke-linecap", "round"),
    ]),
  ])
}

fn wall(n: grid.Node, charged: Bool) {
  let top = int.max(0, n.at.y - grid.wall_span)
  let bottom = int.min(grid.height, n.at.y + grid.wall_span)
  let line = path(Point(n.at.x, top), Point(n.at.x, bottom))
  svg.g(
    [
      a.class(ink(n.owner)),
      attr("stroke", "currentColor"),
      attr("stroke-linecap", "round"),
    ],
    [
      svg.path([
        attr("d", line),
        attr("stroke-width", "26"),
        attr("opacity", case charged {
          True -> ".16"
          False -> ".06"
        }),
      ]),
      svg.path([
        attr(
          "d",
          line
            <> "M"
            <> num(n.at.x - 10)
            <> " "
            <> num(top)
            <> "h20M"
            <> num(n.at.x - 10)
            <> " "
            <> num(bottom)
            <> "h20",
        ),
        attr("stroke-width", "6"),
        attr("fill", "none"),
        attr("stroke-dasharray", case charged {
          True -> "none"
          False -> "9 10"
        }),
        attr("opacity", case charged {
          True -> ".95"
          False -> ".52"
        }),
      ]),
    ],
  )
}

fn zones(m: Model, n: grid.Node) {
  let b = m.plan.board
  let selected = m.selected == grid.Focus(n.id)
  case dict.get(b.devices, n.id), selected {
    Ok(grid.Shooter), _ -> [lane(n, selected)]
    Ok(grid.Shield), _ -> [
      wall(
        n,
        grid.stored(m, n.id) > 0 && grid.project(b, n.id, n.id) == Error(Nil),
      ),
    ]
    Error(_), True ->
      case grid.online(m, n.id) && !grid.core(n.id) {
        True -> [lane(n, True), wall(n, False)]
        False -> []
      }
    _, _ -> []
  }
}

fn hull(b: grid.Board, n: grid.Node, mini: Bool) {
  let hp = grid.health(b, n.id)
  case mini, grid.core(n.id), hp == 5 {
    True, _, _ -> element.none()
    _, True, _ ->
      h.span(
        [
          a.class(
            "pointer-events-none absolute top-full left-1/2 -translate-x-1/2 mt-0.5 font-mono text-[clamp(10px,1.8cqw,15px)] tracking-wider "
            <> ink(n.owner),
          ),
        ],
        [text("CORE")],
      )
    _, _, True -> element.none()
    _, _, _ ->
      h.span(
        [
          a.class(
            "pointer-events-none absolute top-full w-full left-0 flex gap-px",
          ),
        ],
        list.map(list.range(1, 5), fn(i) {
          h.span(
            [
              a.class(
                "h-1 flex-1 "
                <> case i <= hp {
                  True -> "bg-orange-300"
                  False -> "bg-zinc-600"
                },
              ),
            ],
            [],
          )
        }),
      )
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
  let barriers = grid.walls(board, grid.node(board, l.a).owner, a, b)
  let options = list.map([50, 35, 65, 25, 75, 15, 85, 10, 90], at)
  let clear =
    list.find(options, fn(p) {
      !list.any(nodes, fn(n) { grid.distance2(p, n.at) < 52 * 52 })
      && !list.any(barriers, fn(hit) { grid.distance2(p, hit.1) < 55 * 55 })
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
  let cut = grid.stopped(model, l) > 0
  let motion = case trace.projected, cut {
    0, _ | _, True -> flow
    _, _ -> trace.projected
  }
  let d = case motion < 0 {
    True -> path(b.at, a.at)
    False -> path(a.at, b.at)
  }
  let selected = model.selected == grid.Wire(l.a, l.b)
  let color = case
    selected,
    trace.limited || cut,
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
    case motion, model.live {
      0, _ | _, Some(_) -> element.none()
      _, _ ->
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

fn warning(at: Point) {
  svg.g(
    [attr("transform", "translate(" <> num(at.x) <> " " <> num(at.y) <> ")")],
    [
      svg.path([
        attr("d", "M0 -21L21 0L0 21L-21 0Z"),
        a.class("fill-zinc-950 stroke-orange-300"),
        attr("stroke-width", "3"),
      ]),
      svg.path([
        attr("d", "M3 -14L-9 2H-1L-4 14L9 -2H1Z"),
        a.class("fill-orange-300"),
      ]),
    ],
  )
}

fn hazards(m: Model, q: grid.Proposal) {
  let b = m.plan.board
  grid.walls(b, grid.active(m), grid.node(b, q.from).at, q.at)
}

fn pointer_line(model: Model) -> Element(Msg) {
  case model.selected {
    grid.Aim(p) | grid.Pulling(_, p) ->
      case preview(model, p) {
        Ok(q) ->
          svg.g([], [
            svg.path([
              attr("d", path(grid.node(model.plan.board, q.from).at, q.at)),
              attr("stroke-dasharray", "10 8"),
              attr("stroke-width", "4"),
              attr("stroke", "currentColor"),
              a.class(ink(grid.active(model))),
            ]),
            svg.g([], list.map(hazards(model, q), fn(hit) { warning(hit.1) })),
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

fn sketch(model: Model, lines: List(Trace)) -> Element(Msg) {
  let board = model.plan.board
  h.svg(
    [
      attr("preserveAspectRatio", "none"),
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
        list.flat_map(dict.values(board.nodes), zones(model, _)),
        list.map(lines, wire(model, _)),
        list.flat_map(lines, fn(t) {
          let l = t.link
          case
            grid.stopped(model, l) > 0
            && { model.live == None || model.selected == grid.Wire(l.a, l.b) }
          {
            True -> {
              let a = grid.node(board, l.a)
              let b = grid.node(board, l.b)
              grid.walls(board, a.owner, a.at, b.at)
              |> list.map(fn(hit) { warning(hit.1) })
            }
            False -> []
          }
        }),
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
  let b = model.plan.board
  let device = dict.get(b.devices, n.id)
  let role = case grid.core(n.id), device {
    True, _ -> "core"
    _, Ok(kind) -> string.lowercase(device_name(kind))
    _, _ -> "junction"
  }
  let upgrading = grid.core(n.id) && grid.offline(model, n.owner)
  let building = grid.pending(model.plan.board, n.id)
  let local = grid.available(model, n.id)
  let value = case grid.project(b, n.id, n.id), upgrading, building {
    _, True, _ -> "Ⅱ"
    _, _, True -> "…"
    Ok(p), _, _ -> num(grid.progress(p)) <> "%"
    _, _, _ ->
      case grid.core(n.id) {
        True -> energy(grid.production(n.level))
        False -> energy(grid.stored(model, n.id))
      }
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
    <> case building {
      True -> ""
      False ->
        " · "
        <> energy(local)
        <> case grid.lost_input(model, n.id) > 0 {
          True -> " before shield losses"
          False -> " available here"
        }
    }
    <> case grid.core(n.id) || building {
      True -> ""
      False -> " · " <> energy(grid.stored(model, n.id)) <> " of 2 stored"
    }
    <> " · "
    <> num(grid.health(b, n.id))
    <> " HP"
  let token =
    h.span([a.class("relative block w-full")], [
      piece(n.owner, value, grid.core(n.id), grid.stored(model, n.id)),
      hull(b, n, mini),
      case device {
        Error(_) -> element.none()
        Ok(kind) ->
          h.span(
            [
              a.class(
                "absolute -top-1 -right-1 w-[48%] max-w-7 flex justify-center rounded-full bg-zinc-950 p-0.5 ring-1 ring-current "
                <> case kind {
                  grid.Shooter -> "text-orange-300"
                  grid.Shield -> "text-teal-300"
                },
              ),
            ],
            [device_icon(kind)],
          )
      },
    ])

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

fn slot_label(model: Model, l: grid.Link) {
  case model.live {
    None ->
      energy(int.absolute_value(grid.current(model, l)))
      <> "/"
      <> energy(grid.capacity(model, l))
    Some(data) -> {
      let used = case dict.get(data.slots, #(l.a, l.b)) {
        Ok(n) -> n
        Error(_) -> 0
      }
      num(used) <> "/" <> num(grid.capacity(model, l) / grid.unit)
    }
  }
}

fn rating(model: Model, trace: Trace, locked: Bool) -> Element(Msg) {
  let l = trace.link
  let board = model.plan.board
  let cap = grid.capacity(model, l)
  let paused = grid.paused(board, l)
  let #(mark, suffix) = case grid.project(board, l.a, l.b) {
    Ok(p) -> {
      let progress = num(grid.progress(p)) <> "%"
      let mark = case p.left {
        0 -> "✓"
        _ -> progress
      }
      case l.rating > 0 && p.left > 0 {
        True -> #("Ⅱ" <> mark, " · building " <> progress <> " · closed")
        False -> #(mark, " · building " <> progress)
      }
    }
    Error(_) ->
      case paused {
        True -> #("Ⅱ", " · switched off")
        False -> #(energy(cap), " · " <> energy(cap) <> " usable")
      }
  }
  let flow =
    energy(int.absolute_value(grid.current(model, l))) <> "/" <> energy(cap)
  let value = case grid.project(board, l.a, l.b), paused {
    Error(_), False -> slot_label(model, l)
    _, _ -> mark
  }
  let stopped = grid.stopped(model, l)
  let label =
    "Conduit "
    <> num(l.a + 1)
    <> "–"
    <> num(l.b + 1)
    <> " · capacity "
    <> num(l.rating)
    <> suffix
    <> case model.live {
      None -> " · flow " <> flow
      Some(_) ->
        " · dots "
        <> slot_label(model, l)
        <> " · delivered "
        <> energy(int.absolute_value(grid.current(model, l)))
        <> " per 5s"
    }
    <> case stopped {
      0 -> ""
      _ -> " · shield stopped " <> energy(stopped)
    }
  let color = case
    grid.owner(board, l),
    stopped > 0 || trace.limited || cap != l.rating * grid.unit
  {
    _, True -> "text-orange-300"
    Some(side), _ -> ink(side)
    None, _ -> "text-violet-300"
  }
  let badge =
    h.span(
      [
        a.class(
          "absolute left-1/2 -translate-x-1/2 whitespace-nowrap bg-zinc-900 ring-1 ring-zinc-600 px-1 text-[max(11px,1.8cqw)] font-mono leading-tight "
          <> color,
        ),
      ],
      [text(value)],
    )
  pin(
    trace.center,
    True,
    ui.board_cell(
      label,
      model.selected == grid.Wire(l.a, l.b),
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
  case grid.lost_input(model, q.from) > 0 {
    True -> "Shield on feed"
    False ->
      case model.live {
        None -> duration(grid.turns(model, q))
        Some(_) -> energy(grid.build_power(model, q.from)) <> " available"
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
      let #(at, valid, junction) = case preview(model, p) {
        Ok(q) -> #(q.at, True, q.junction)
        _ -> #(p, False, True)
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

@external(javascript, "../../games/grid.ffi.mjs", "direction")
fn direction(dx: Int, dy: Int) -> #(Int, Int)

fn nudge(x: Int, y: Int) {
  let #(dx, dy) = direction(x, y)
  grid.Nudge(dx, dy)
}

fn placement_keys() -> Attribute(Msg) {
  use ev <- event.on("keydown")
  let msg = case decode.run(ev, decode.at(["key"], decode.string)) {
    Ok("ArrowLeft") -> nudge(-12, 0)
    Ok("ArrowRight") -> nudge(12, 0)
    Ok("ArrowUp") -> nudge(0, -12)
    Ok("ArrowDown") -> nudge(0, 12)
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

/// Keep the same drag handle mounted through every pointer event.
pub fn tray(model: Model) -> Element(Msg) {
  let locked = locked(model)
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
      [h.span([a.class("block w-10 shrink-0")], [piece(side, "+", False, 0)])],
    ),
  ])
}

fn wheel(at: Point, label: String, options: List(Element(Msg))) -> Element(Msg) {
  h.div(
    [
      a.class("grid-radial"),
      a.style([
        #("--x", percent(at.x, grid.width)),
        #("--y", percent(at.y, grid.height)),
      ]),
    ],
    [ui.radial_menu(label, options, grid.Cancel)],
  )
}

fn radial(model: Model, lines: List(Trace)) -> Element(Msg) {
  let b = model.plan.board
  let side = grid.active(model)
  let connect =
    ui.radial_action(
      "Connect",
      "",
      element.none(),
      color(side),
      !grid.offline(model, side),
      grid.BeginLink,
    )
  case model.selected {
    grid.Focus(id) -> {
      let n = grid.node(b, id)
      let funded = grid.build_power(model, id) > 0
      case
        n.owner == side && !grid.pending(b, id),
        grid.core(id),
        dict.has_key(b.devices, id)
      {
        True, True, _ -> {
          let dark = grid.offline(model, side)
          let allowed = case model.live {
            None -> dark || grid.can_upgrade(model, id)
            Some(_) ->
              !dark
              && n.level < grid.max_level
              && grid.connected(model) >= n.level
          }
          let next = num({ n.level + 1 } * grid.per_level)
          let upgrade = case n.level < grid.max_level {
            True ->
              h.div(
                [
                  a.class(
                    "w-[68px] mr-[112px] text-[11px] leading-4 text-center",
                  ),
                ],
                [
                  ui.form_checkbox(
                    "Upgrade to " <> next,
                    "grid-upgrade",
                    allowed,
                    dark,
                    grid.CheckUpgrade,
                  ),
                ],
              )
            False ->
              ui.radial_action(
                "Max level",
                "",
                element.none(),
                ui.ColorNeutral,
                False,
                grid.Cancel,
              )
          }
          wheel(n.at, "Core actions", [upgrade, connect])
        }
        True, False, False ->
          wheel(n.at, "Junction actions", [
            ui.radial_action(
              "Shooter",
              "3",
              device_icon(grid.Shooter),
              ui.ColorOrange,
              funded,
              grid.Install(grid.Shooter),
            ),
            ui.radial_action(
              "Shield",
              "2",
              device_icon(grid.Shield),
              ui.ColorTeal,
              funded,
              grid.Install(grid.Shield),
            ),
            connect,
          ])
        _, _, _ -> element.none()
      }
    }
    grid.Wire(a, b_id) ->
      case list.find(lines, fn(t) { t.link.a == a && t.link.b == b_id }) {
        Ok(t) -> {
          let l = t.link
          case grid.owner(b, l) == Some(side) && l.rating > 0 {
            True -> {
              let can = case model.live {
                Some(_) -> grid.project(b, l.a, l.b) == Error(Nil)
                None -> grid.can_switch(model, l)
              }
              let #(widen, bill) = case grid.redraw(model, a, b_id) {
                Ok(q) -> #(True, num(grid.dots(q.cost)) <> " dots")
                Error(_) -> #(False, "×2")
              }
              wheel(t.center, "Conduit actions", [
                ui.radial_action(
                  "Widen",
                  bill,
                  element.none(),
                  color(side),
                  widen,
                  grid.Upgrade,
                ),
                ui.radial_action(
                  case grid.paused(b, l) {
                    True -> "Switch on"
                    False -> "Switch off"
                  },
                  "",
                  element.none(),
                  ui.ColorNeutral,
                  can,
                  grid.ToggleLine(a, b_id),
                ),
              ])
            }
            False -> element.none()
          }
        }
        _ -> element.none()
      }
    _ -> element.none()
  }
}

fn locked(model: Model) {
  model.menu_open
  || model.confirming
  || case model.live {
    Some(data) -> data.locked
    None -> grid.won(model.start)
  }
}

/// The same accessible board handles local turns, live play and spectating.
pub fn field(model: Model, mini: Bool) -> Element(Msg) {
  let locked = locked(model)
  let board = model.plan.board
  let route = case model.selected, locked {
    grid.Focus(id), False ->
      case !grid.online(model, id) {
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
  // Keep the captured button in place while the opponent builds. Dictionary
  // iteration can reorder existing nodes when a snapshot adds a junction.
  let nodes =
    element.keyed(
      h.div([a.class("contents")], _),
      dict.values(board.nodes)
        |> list.sort(fn(left, right) { int.compare(left.id, right.id) })
        |> list.map(fn(n) { #(num(n.id), terminal(model, n, mini, locked)) }),
    )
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
        attr("data-seat", string.lowercase(name(grid.active(model)))),
        case mini {
          True -> a.none()
          False -> a.id("grid-field")
        },
        a.role("group"),
        attr("aria-label", "Grid field"),
      ],
      [
        background,
        sketch(model, lines),
        case model.live {
          Some(_) ->
            h.canvas([
              a.id("grid-motion"),
              a.class("pointer-events-none absolute inset-0 w-full h-full"),
              attr("aria-hidden", "true"),
            ])
          None -> element.none()
        },
        nodes,
        ..list.append(tools, [
          ghost(model),
          case mini || locked {
            True -> element.none()
            False -> radial(model, lines)
          },
        ])
      ],
    )
  case mini {
    True -> surface
    False -> h.div([a.class("grid-frame")], [surface])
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
      dict.from_list([#(3, grid.Shooter), #(4, grid.Shield)]),
      dict.new(),
      dict.new(),
      dict.new(),
    )
  let demo = grid.Model(..start, start: board, plan: grid.fresh(board, Teal))
  ui.GameCard(
    route: routes.Grid,
    title: "Grid",
    subtitle: "Power networks",
    players: "1–2 players",
    detail: "Real time",
    description: "Power shooters and shields to take down a rival core against the computer or a friend.",
    link: "Play Grid →",
    preview: field(demo, True),
  )
}

fn progress_label(model: Model, p: grid.Project) {
  let base =
    num(grid.progress(p)) <> "% · " <> num(grid.dots(p.left)) <> " dots left"
  let loss = grid.lost_input(model, p.from)
  case
    loss,
    model.live,
    grid.node(model.plan.board, p.from).owner == grid.active(model),
    grid.assigned(model, p)
  {
    amount, _, _, _ if amount > 0 ->
      base <> "\n" <> stopped_label(model, amount)
    _, None, True, amount if amount > 0 ->
      base <> " · " <> energy(amount) <> " assigned this turn."
    _, _, _, _ -> base
  }
}

fn stopped_label(m: Model, amount: Int) {
  "Shield stopped " <> energy(amount) <> cycle_label(m)
}

fn cycle_label(m: Model) {
  case m.live {
    None -> " this turn"
    Some(_) -> " / 5s"
  }
}

fn describe(m: Model, id: Int) -> String {
  let b = m.plan.board
  let n = grid.node(b, id)
  let supply = energy(grid.available(m, id))
  let health = num(grid.health(b, id)) <> " HP"
  let loss = grid.lost_input(m, id)
  let local = case loss {
    0 -> supply <> " power · " <> energy(grid.stored(m, id)) <> "/2 stored"
    _ -> stopped_label(m, loss)
  }
  let own = n.owner == grid.active(m)
  case
    list.find(b.projects, fn(p) { p.junction && p.to == id }),
    grid.core(id),
    dict.get(b.devices, id)
  {
    Ok(p), _, _ -> "Junction · " <> progress_label(m, p)
    _, True, _ ->
      case own, grid.offline(m, n.owner), grid.connected(m) < n.level {
        False, _, _ ->
          name(n.owner) <> " core · " <> health <> " · " <> supply <> " power"
        _, True, _ -> "Core offline · Devices use stored energy"
        _, _, _ if n.level == grid.max_level ->
          "Core at maximum output · " <> health
        _, _, True ->
          "Connect "
          <> num(n.level - grid.connected(m))
          <> " more to upgrade · "
          <> health
        _, _, False ->
          "Upgrade · "
          <> num(grid.dots(grid.production(n.level)))
          <> " dots\nAll core power goes here"
      }
    _, _, Ok(kind) ->
      case grid.project(b, id, id) {
        Ok(p) -> device_name(kind) <> " · " <> progress_label(m, p)
        Error(_) -> {
          let rate = grid.feed(b, id)
          let blocked = case kind {
            grid.Shooter -> 0
            grid.Shield -> grid.absorbed(m, id)
          }
          let status = case grid.ready(b, id, kind) {
            _ if blocked > 0 -> "active"
            True -> "ready"
            False if rate > 0 -> "charging"
            False ->
              case kind == grid.Shield && grid.stored(m, id) > 0 {
                True -> "on reserve"
                False -> "no supply"
              }
          }
          let detail = case m.live, kind {
            _, grid.Shield if blocked > 0 ->
              "Stopped " <> energy(blocked) <> cycle_label(m) <> " · 3 for 1"
            _, grid.Shooter if loss > 0 && rate == 0 -> stopped_label(m, loss)
            Some(_), grid.Shooter -> {
              let per_second = energy(rate / 5)
              let shots = case grid.target(b, n) {
                None -> "No target"
                Some(_) -> per_second <> " shots/s"
              }
              per_second <> " energy/s · " <> shots
            }
            Some(_), grid.Shield -> energy(rate / 5) <> " energy/s · 1 stops 3"
            None, grid.Shield -> "Stops 3 per 1 · 1.25 per shot"
            None, _ -> energy(rate) <> " this turn"
          }
          device_name(kind)
          <> " "
          <> status
          <> " · "
          <> health
          <> "\n"
          <> detail
        }
      }
    _, _, Error(_) ->
      case own {
        True -> local <> "\n1 per shot · 1.25 per block"
        False -> name(n.owner) <> " junction · " <> health <> "\n" <> local
      }
  }
}

/// The console is always in the square, including during placement.
pub fn hint(m: Model) -> String {
  let b = m.plan.board
  case m.feedback, m.selected {
    note, _ if note != "" -> note
    _, grid.Focus(id) -> describe(m, id)
    _, grid.Wire(a, z) ->
      case grid.line(b, a, z), grid.project(b, a, z) {
        Ok(l), Ok(p) if l.rating > 0 -> "Closed · " <> progress_label(m, p)
        _, Ok(p) -> "Conduit · " <> progress_label(m, p)
        Ok(l), _ -> {
          let flow = int.absolute_value(grid.current(m, l))
          let cut = grid.stopped(m, l)
          case cut, m.live, grid.paused(b, l) {
            _, _, True -> "Switched off · " <> num(l.rating) <> " slots"
            0, Some(_), _ ->
              slot_label(m, l)
              <> " dots · "
              <> energy(flow)
              <> " delivered / 5s"
              <> case grid.redraw(m, a, z) {
                Ok(_) -> "\nWidening pauses flow"
                _ -> ""
              }
            0, None, _ ->
              "Flow "
              <> slot_label(m, l)
              <> case grid.redraw(m, a, z) {
                Ok(q) -> " · Widen for " <> num(grid.dots(q.cost)) <> " dots"
                _ -> ""
              }
            _, _, _ ->
              "Sent "
              <> energy(flow + cut)
              <> " · Shield stopped "
              <> energy(cut)
              <> "\nDelivered "
              <> energy(flow)
              <> cycle_label(m)
          }
        }
        _, _ -> ""
      }
    _, grid.Clash(i) ->
      case list.first(list.drop(m.plan.supply.crossings, i)) {
        Ok(c) if c.live -> "Crossing cancels 1 on each line."
        _ -> "Crossing inactive."
      }
    _, grid.Aim(p) | _, grid.Pulling(_, p) ->
      case preview(m, p) {
        Ok(q) -> {
          let kind = case q.junction, q.rating {
            True, _ -> "Junction"
            _, 1 -> "Connect"
            _, _ -> "Widen to " <> num(q.rating)
          }
          let caution = case grid.crossings_ahead(m, q) {
            [] -> ""
            _ -> " · Crossing"
          }
          kind
          <> " · "
          <> num(grid.dots(q.cost))
          <> " dots · "
          <> case hazards(m, q) {
            [] if q.rating > 1 -> "Closes line"
            [] -> estimate(m, q)
            _ -> "Enemy wall"
          }
          <> caution
        }
        Error(reason) -> reason
      }
    _, grid.Linking(_) -> "Tap a friendly node to connect or widen."
    _, grid.Idle -> {
      let active =
        list.filter(b.projects, fn(p) {
          grid.node(b, p.from).owner == grid.active(m) && p.left > 0
        })
      case active, dict.size(b.nodes) {
        [p], _ -> {
          let name = case grid.line(b, p.from, p.to) {
            Ok(l) if l.rating > 0 -> "Closed for widening"
            Ok(_) if p.junction -> "Junction"
            Ok(_) -> "Conduit"
            _ -> "Device"
          }
          name <> " · " <> progress_label(m, p)
        }
        [_, _, ..], _ ->
          num(list.length(active))
          <> " builds sharing power\n10 dots = 1 energy"
        [], 2 -> "Drag from your core or + to build a junction."
        _, _ -> "10 dots = 1 energy · Retrace to widen"
      }
    }
  }
}
