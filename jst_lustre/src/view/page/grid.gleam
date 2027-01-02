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
import gleam/result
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
pub fn piece(side: Side, value: String, core: Bool, charge: Int) -> Element(msg) {
  let chars = string.length(value)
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
        attr("opacity", case value {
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
        value,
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
          grid.Accumulator -> "M9 3h6M6 6h12v15H6ZM9 12h6M12 9v6M9 18h6"
          grid.Shield ->
            "M12 2 21 6v5c0 5-4 9-9 11-5-2-9-6-9-11V6ZM8 12l3 3 5-6"
        }),
      ]),
    ],
  )
}

fn device_name(kind: grid.Device) -> String {
  case kind {
    grid.Shooter -> "Attack"
    grid.Shield -> "Shield"
    grid.Accumulator -> "Storage"
  }
}

fn range(b: grid.Board, n: grid.Node, selected: Bool) {
  let heading =
    result.unwrap(dict.get(b.tech.headings, n.id), 0)
    + case n.owner {
      Teal -> 0
      Pink -> 180
    }
  let active =
    !grid.upgrading(b, n.id, n.id) && grid.project(b, n.id, n.id) == Error(Nil)
  svg.g(
    [
      a.class("stroke-orange-300"),
      attr("stroke-width", "3"),
      attr("fill", "none"),
    ],
    [
      case selected {
        True ->
          svg.circle([
            attr("cx", num(n.at.x)),
            attr("cy", num(n.at.y)),
            attr("r", num(grid.reach(b, n.id))),
            a.class("fill-orange-300"),
            attr("fill-opacity", ".07"),
            attr("stroke-dasharray", "10 8"),
            attr("stroke-opacity", ".9"),
          ])
        False -> element.none()
      },
      case selected && active && grid.reach(b, n.id) > 0, grid.target(b, n) {
        True, Some(v) ->
          svg.g([], [
            svg.path([
              attr("d", path(n.at, v.at)),
              attr("stroke-dasharray", "5 7"),
              attr("stroke-width", "5"),
            ]),
            svg.circle([
              attr("cx", num(v.at.x)),
              attr("cy", num(v.at.y)),
              attr("r", "52"),
              attr("stroke-width", "4"),
              attr("stroke-dasharray", "25 16"),
            ]),
          ])
        _, _ -> element.none()
      },
      case active && grid.reach(b, n.id) > 0 {
        True ->
          svg.path([
            attr(
              "transform",
              "translate("
                <> num(n.at.x)
                <> " "
                <> num(n.at.y)
                <> ") rotate("
                <> num(heading)
                <> ")",
            ),
            attr("d", "M55 -13L69 0 55 13"),
            attr("stroke-linecap", "round"),
            attr("stroke-width", "6"),
          ])
        False -> element.none()
      },
    ],
  )
}

fn wall(b: grid.Board, n: grid.Node, charged: Bool) {
  let top = int.max(0, n.at.y - grid.span(b, n.id))
  let bottom = int.min(grid.height, n.at.y + grid.span(b, n.id))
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
  list.append(
    case grid.reach(b, n.id) > 0 {
      True -> [range(b, n, selected)]
      False -> []
    },
    case grid.span(b, n.id) > 0 {
      True -> [wall(b, n, grid.shielding(m, n.id))]
      False -> []
    },
  )
}

fn hull(b: grid.Board, n: grid.Node, mini: Bool) {
  let hp = grid.health(b, n.id)
  case mini, grid.core(n.id), hp == grid.max_hp(n) {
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
                <> case i * grid.max_hp(n) <= hp * 5 {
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
  let core = grid.core(n.id)
  let role = case core {
    True -> "core"
    False -> "junction"
  }
  let building = grid.pending(b, n.id)
  let local = grid.available(model, n.id)
  let size = grid.storage_size(b, n.id)
  let charge = grid.stored(model, n.id)
  let arc = charge * grid.storage_limit / int.max(1, size)
  let attack = grid.reach(b, n.id)
  let shield = grid.span(b, n.id)
  let funding = dict.get(b.tech.funding, n.id)
  let upgrading = grid.upgrading(b, n.id, n.id) || funding != Error(Nil)
  let value = case building, core {
    True, _ -> "…"
    _, True -> energy(grid.production(n.invest))
    _, _ -> energy(local)
  }
  let title =
    name(n.owner)
    <> " "
    <> role
    <> " "
    <> num(n.id + 1)
    <> case building, upgrading, core {
      True, _, _ -> " · building"
      _, True, _ -> " · offline · upgrading"
      _, _, True ->
        " · "
        <> value
        <> case model.live {
          None -> " per turn"
          Some(_) -> " per " <> num(grid.cycle_seconds(model)) <> "s"
        }
      _, _, _ -> ""
    }
    <> " · "
    <> energy(local)
    <> " available here · "
    <> num(grid.health(b, n.id))
    <> " HP"
    <> case core {
      True -> ""
      False ->
        " · Range "
        <> num(attack)
        <> " · Shield "
        <> num(2 * shield)
        <> " · "
        <> energy(charge)
        <> " of "
        <> energy(size)
        <> " stored"
        <> case funding {
          Ok(d) -> " · Funding " <> device_name(d)
          _ -> ""
        }
    }
  let token =
    h.span([a.class("relative block w-full")], [
      piece(n.owner, value, grid.core(n.id), arc),
      case attack > 0, dict.get(b.tech.work, n.id) {
        True, Ok(work) if work > 0 && !upgrading ->
          h.svg(
            [
              a.class("pointer-events-none absolute inset-0 w-full h-full"),
              attr("viewBox", "0 0 100 100"),
              attr("aria-hidden", "true"),
            ],
            [
              svg.circle([
                attr("cx", "50"),
                attr("cy", "50"),
                attr("r", "44"),
                attr("fill", "none"),
                attr("pathLength", num(grid.shot_cost)),
                attr(
                  "stroke-dasharray",
                  num(work) <> " " <> num(grid.shot_cost),
                ),
                attr("transform", "rotate(-90 50 50)"),
                attr("stroke-width", "4"),
                attr("stroke-linecap", "round"),
                a.class("stroke-orange-300"),
              ]),
            ],
          )
        _, _ -> element.none()
      },
      hull(b, n, mini),
      badge(grid.Shooter, attack > 0, "-right-1 -top-1 text-orange-300"),
      badge(grid.Shield, shield > 0, "-left-1 -top-1 text-teal-300"),
      badge(grid.Accumulator, size > 0, "-right-1 -bottom-1 text-amber-300"),
    ])
  let drag = case !mini && !locked {
    True -> gestures(n.id)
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
        True,
        drag,
        h.span(
          [
            a.classes([
              #("block w-full", True),
              #("rounded-full", True),
              #(
                "opacity-60 outline-dashed outline-1 outline-zinc-300",
                building,
              ),
              #(
                "opacity-60",
                !building && !upgrading && local == 0 && !core && shield == 0,
              ),
              #("ring-2 ring-white", here),
              #("grid-charging", upgrading),
              #("grid-wait", pressing(model, n.id)),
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
      num(used) <> "/" <> energy(grid.capacity(model, l))
    }
  }
}

fn push(model: Model, l: grid.Link) -> grid.Push {
  case dict.get(model.plan.pushes, grid.key(l.a, l.b)) {
    Ok(value) -> value
    Error(_) -> grid.Push(0, 0)
  }
}

fn rating(model: Model, trace: Trace, locked: Bool) -> Element(Msg) {
  let l = trace.link
  let board = model.plan.board
  let cap = grid.capacity(model, l)
  let paused = grid.paused(board, l)
  let pressure = push(model, l)
  let width = energy(grid.width_of(board, l))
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
  let flow =
    energy(int.absolute_value(grid.current(model, l))) <> "/" <> energy(cap)
  let value = case grid.project(board, l.a, l.b), paused {
    Error(_), False if pressure.overflow > 0 -> slot_label(model, l) <> "↗"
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
    <> width
    <> suffix
    <> " · push "
    <> energy(pressure.amount)
    <> " · overflow "
    <> energy(pressure.overflow)
    <> case model.live {
      None -> " · flow " <> flow
      Some(_) ->
        " · dots "
        <> slot_label(model, l)
        <> " · delivered "
        <> energy(int.absolute_value(grid.current(model, l)))
        <> " per "
        <> num(grid.cycle_seconds(model))
        <> "s"
    }
    <> case stopped {
      0 -> ""
      _ -> " · shield stopped " <> energy(stopped)
    }
  let color = case
    grid.owner(board, l),
    stopped > 0 || trace.limited || cap != grid.width_of(board, l)
  {
    _, True -> "text-orange-300"
    Some(side), _ -> ink(side)
    None, _ -> "text-violet-300"
  }
  let badge =
    h.span(
      [
        a.class(
          "absolute left-1/2 top-1/2 -translate-x-1/2 -translate-y-1/2 whitespace-nowrap bg-zinc-900 ring-1 ring-zinc-600 px-1 text-[max(11px,1.8cqw)] font-mono leading-tight "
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
      h.span(
        [
          a.classes([
            #("block w-full aspect-square rounded-full", True),
            #("ring-2 ring-white", model.selected == grid.Wire(l.a, l.b)),
          ]),
        ],
        [badge],
      ),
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

fn pointer(kind: String) -> Attribute(Msg) {
  use ev <- event.on(kind)
  case field_point(ev, grid.width, grid.height), kind {
    #("tray", _, _), "pointerup" -> Ok(grid.TapTray)
    #("field", x, y), "pointermove" -> Ok(grid.Drag(Point(x, y)))
    #("field", x, y), _ -> Ok(grid.Drop(Point(x, y)))
    _, _ -> Error([])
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
        pointer("pointerdown"),
        pointer("pointermove"),
        pointer("pointerup"),
        event.on("pointercancel", fn(_) { Ok(grid.Cancel) }),
        placement_keys(),
      ],
      [h.span([a.class("block w-10 shrink-0")], [piece(side, "+", False, 0)])],
    ),
  ])
}

fn badge(kind: grid.Device, show: Bool, place: String) {
  case show {
    False -> element.none()
    True ->
      h.span(
        [
          a.class(
            "pointer-events-none absolute w-[40%] max-w-6 flex justify-center rounded-full bg-zinc-950 p-0.5 ring-1 ring-current "
            <> place,
          ),
        ],
        [device_icon(kind)],
      )
  }
}

fn pressing(m: Model, site: Int) {
  case m.press {
    Some(p) -> p.site == site && !p.held && !p.dragging
    _ -> False
  }
}

@external(javascript, "../../games/grid.ffi.mjs", "beginPress")
fn begin_press(ev: Dynamic) -> #(Int, Int, Int, Int, Bool, Int, Int, Int, Int)

@external(javascript, "../../games/grid.ffi.mjs", "pointerSample")
fn sample(ev: Dynamic, w: Int, h: Int) -> #(Int, Int, Int, Int, Int, String)

fn gestures(site: Int) -> List(Attribute(Msg)) {
  let lost = fn(ev) {
    case decode.run(ev, decode.at(["pointerId"], decode.int)) {
      Ok(id) -> Ok(grid.Lost(id))
      Error(_) -> Error([])
    }
  }
  [
    event.on("contextmenu", fn(ev) {
      event.prevent_default(ev)
      Error([])
    }),
    event.on("pointerdown", fn(ev) {
      let #(token, id, x, y, touch, u, v, w, h) = begin_press(ev)
      case id {
        -1 -> Error([])
        _ ->
          Ok(
            grid.Pressed(grid.Press(
              token,
              id,
              site,
              x,
              y,
              touch,
              Point(u, v),
              Point(w, h),
              False,
              False,
              "",
              0,
            )),
          )
      }
    }),
    event.on("pointermove", fn(ev) {
      let #(id, x, y, u, v, area) = sample(ev, grid.width, grid.height)
      Ok(grid.Motion(id, x, y, Point(u, v), area))
    }),
    event.on("pointerup", fn(ev) {
      let #(id, _, _, u, v, _) = sample(ev, grid.width, grid.height)
      Ok(grid.Lift(id, Point(u, v)))
    }),
    event.on("pointercancel", lost),
    event.on("lostpointercapture", lost),
    event.on("gridcancel", lost),
  ]
}

// All offsets are screen pixels. Leave room for a thumb under the choices.
// The readout sits above the row, or alongside it on short landscape screens.
// Positions stay fixed while sliding between fields.
type HoldLayout {
  HoldLayout(row: Point, spacing: Int, bend: Int, readout: Point)
}

// Half the 168px readout plus 6px of clearance from the screen edge.
const readout_edge = 90

fn hold_layout(p: grid.Press) {
  let Point(x, y) = p.origin
  let Point(w, h) = p.bounds
  case p.touch {
    False -> {
      let left = int.clamp(x, 118, w - 118)
      case y < h / 2 {
        True ->
          HoldLayout(Point(left, int.min(y + 80, h - 84)), 78, 46, p.origin)
        False -> HoldLayout(Point(left, int.max(y - 80, 84)), 78, -46, p.origin)
      }
    }
    True -> {
      // Keep adjacent labels clear of the finger when sliding sideways.
      let spacing = 96
      let edge = 44 + spacing
      let left = int.clamp(x, edge, w - edge)
      let top = int.max(42, y - 96)
      case y >= 248, y >= 126 && w >= 480 {
        True, _ ->
          HoldLayout(Point(left, top), spacing, 0, Point(left, top - 116))
        False, True -> {
          // Reserve the label, its margins and a full target on
          // the far side of the finger. Never move a target mid-gesture.
          let clearance = int.min(w - edge, 2 * readout_edge + spacing + 124)
          let #(row, label) = case x < w / 2 {
            True -> #(int.min(left, w - clearance), w - readout_edge)
            False -> #(int.max(left, clearance), readout_edge)
          }
          HoldLayout(
            Point(row, top),
            spacing,
            0,
            Point(label, int.max(34, top - 64)),
          )
        }
        False, False -> {
          // Near the top, clear the grip before opening towards the player.
          let below = int.min(y + 168, h - 42)
          HoldLayout(Point(left, below), spacing, 0, Point(left, below - 116))
        }
      }
    }
  }
}

fn pixels(at: Point) {
  a.style([#("left", num(at.x) <> "px"), #("top", num(at.y) <> "px")])
}

// These are temporary drag targets, not a second set of click handlers.
// Their measured screen bounds also drive hit testing at the board edges.
fn upgrade_fields(m: Model, p: grid.Press, layout: HoldLayout) {
  let b = m.plan.board
  let targets = [
    #(
      grid.Shooter,
      "hold_attack",
      num(grid.reach(b, p.site)),
      "text-orange-300",
    ),
    #(
      grid.Shield,
      "hold_shield",
      num(2 * grid.span(b, p.site)),
      "text-teal-300",
    ),
    #(
      grid.Accumulator,
      "hold_storage",
      energy(grid.storage_size(b, p.site)),
      "text-amber-300",
    ),
  ]
  h.div(
    [
      a.classes([
        #("grid-upgrades", True),
        #("grid-over-score", p.touch && layout.row.y < 108),
        #("grid-over-console", p.touch && p.bounds.y - layout.row.y < 180),
      ]),
      attr("aria-hidden", "true"),
      pixels(layout.row),
    ],
    list.index_map(targets, fn(t, i) {
      let #(kind, key, value, tone) = t
      let dy = case i {
        1 -> layout.bend
        _ -> 0
      }
      h.div(
        [
          attr("data-upgrade", key),
          attr("data-spacing", num(layout.spacing)),
          pixels(Point({ i - 1 } * layout.spacing, dy)),
          a.classes([
            #("grid-upgrade " <> tone, True),
            #("is-active", p.command == key),
          ]),
        ],
        [
          h.span([a.class("w-5")], [device_icon(kind)]),
          text(device_name(kind)),
          h.span([a.class("font-mono text-zinc-100")], [text(value)]),
        ],
      )
    }),
  )
}

/// The same live value appears in the console and above the player's hand.
pub fn hold_status(m: Model, p: grid.Press) -> #(String, String) {
  let b = m.plan.board
  let value = case p.command {
    "hold_attack" -> "Attack range " <> num(grid.reach(b, p.site))
    "hold_shield" -> "Shield width " <> num(2 * grid.span(b, p.site))
    "hold_storage" ->
      "Storage capacity " <> energy(grid.storage_size(b, p.site))
    "hold_core" ->
      "Core output " <> energy(grid.production(grid.node(b, p.site).invest))
    _ -> "Slide to an upgrade"
  }
  let hint = case p.command, m.live {
    "", Some(_) -> "Keep holding to spend power"
    _, None -> "Lift to order this turn"
    "hold_core", Some(_) -> "Offline · Lift to resume"
    _, Some(_) ->
      case grid.available(m, p.site) == 0 {
        True -> "Waiting for power · Lift to stop"
        False -> "Collecting power · Lift to stop"
      }
  }
  #(value, hint)
}

// Before choosing a downward target the hand is still above the row.
// Keep the hint clear of that initial contact, too.
fn readout_position(p: grid.Press, layout: HoldLayout) {
  let Point(x, y) = p.origin
  let Point(w, h) = p.bounds
  case p.held && !grid.core(p.site) {
    True if p.command != "" || layout.row.y < y -> layout.readout
    _ if y < 192 && w >= 480 -> {
      let left = case x < w / 2 {
        True -> x + 208
        False -> x - 208
      }
      let left = int.clamp(left, readout_edge, w - readout_edge)
      let top = case int.absolute_value(left - x) < 190 {
        True -> 34
        False -> 98
      }
      Point(left, int.max(top, y - 64))
    }
    _ if y >= 128 -> Point(int.clamp(x, readout_edge, w - readout_edge), y - 96)
    True -> Point(layout.row.x, int.min(h - 36, layout.row.y + 88))
    False ->
      Point(
        int.clamp(x, readout_edge, w - readout_edge),
        int.min(y + 168, h - 36),
      )
  }
}

fn hold_readout(m: Model, p: grid.Press, layout: HoldLayout) {
  let at = readout_position(p, layout)
  let tone = case p.command {
    "hold_attack" -> "text-orange-300"
    "hold_shield" -> "text-teal-300"
    "hold_storage" | "hold_core" -> "text-amber-300"
    _ -> "text-zinc-100"
  }
  let #(value, hint) = case p.held, grid.core(p.site) {
    False, True -> #("Hold to upgrade core", "")
    False, False -> #("Hold for upgrades", "")
    True, _ -> hold_status(m, p)
  }
  h.div(
    [
      a.classes([
        #("grid-readout " <> tone, True),
        #("grid-pending", !p.held),
        #("grid-over-score", p.held && at.y < 96),
        #("grid-over-console", p.held && p.bounds.y - at.y < 168),
      ]),
      attr("aria-hidden", "true"),
      pixels(at),
    ],
    [
      h.span([a.class("font-semibold")], [text(value)]),
      case p.held {
        True -> h.span([a.class("text-xs text-zinc-100")], [text(hint)])
        False -> element.none()
      },
    ],
  )
}

/// Touch uses the unrotated arena, including its safe margins around the field.
pub fn touch_hold(m: Model) -> Element(Msg) {
  case m.press {
    Some(p) if p.touch && !p.dragging -> {
      let layout = hold_layout(p)
      element.fragment([
        case p.held && !grid.core(p.site) {
          True -> upgrade_fields(m, p, layout)
          False -> element.none()
        },
        case p.held || grid.online(m, p.site) {
          True -> hold_readout(m, p, layout)
          False -> element.none()
        },
      ])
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
            [a.class("absolute inset-0 cursor-crosshair"), pointer("click")],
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
        ..list.append(tools, [ghost(model)])
      ],
    )
  case mini {
    True -> surface
    False ->
      h.div([a.class("grid-frame")], [
        surface,
        case model.press {
          Some(p) if !p.touch && p.held && p.site >= 2 ->
            upgrade_fields(model, p, hold_layout(p))
          _ -> element.none()
        },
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
      dict.from_list([#(2, 150)]),
      dict.from_list([
        #(2, grid.trained(grid.Accumulator)),
        #(3, grid.trained(grid.Shooter)),
        #(4, grid.trained(grid.Shield)),
      ]),
      dict.new(),
      dict.new(),
      dict.new(),
      grid.tech(),
    )
  let demo = grid.Model(..start, start: board, plan: grid.fresh(board, Teal))
  ui.GameCard(
    route: routes.Grid,
    title: "Grid",
    subtitle: "Power networks",
    players: "1–2 players",
    detail: "Real time",
    description: "Build a power network and charge each node to attack, shield or store energy.",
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
    Some(_) -> " / " <> num(grid.cycle_seconds(m)) <> "s"
  }
}

fn describe(m: Model, id: Int) -> String {
  let b = m.plan.board
  let n = grid.node(b, id)
  let own = n.owner == grid.active(m)
  let hp = num(grid.health(b, id)) <> " HP"
  let local = energy(grid.available(m, id)) <> " available"
  let kind = case grid.core(id) {
    True -> " core"
    False -> " node " <> num(id + 1)
  }
  let title = name(n.owner) <> kind <> " · " <> hp
  let stats =
    "Range "
    <> num(grid.reach(b, id))
    <> " · Wall "
    <> num(grid.span(b, id) * 2)
    <> " · Stored "
    <> energy(grid.stored(m, id))
    <> "/"
    <> energy(grid.storage_size(b, id))
  case
    m.panel,
    grid.core(id),
    grid.upgrading(b, id, id),
    dict.get(b.tech.funding, id),
    grid.project(b, id, id)
  {
    grid.ConfirmDestroy, _, _, _, _ -> "Remove this node and all its lines?"
    grid.Targeting, _, _, _, _ ->
      "Tap an enemy in range · Tap its mark to clear\n" <> stats
    _, True, True, _, _ ->
      "Core offline · "
      <> energy(grid.production(n.invest))
      <> cycle_label(m)
      <> case grid.boost(m, id, id) {
        0 -> "\nStop to supply the grid"
        goal -> "\nAuto restart at " <> energy(goal)
      }
    _, True, _, _, _ ->
      title
      <> "\n"
      <> local
      <> case m.live, own {
        Some(_), True -> " · Boost +4 costs " <> energy(600 + n.invest)
        _, _ -> " · " <> energy(grid.production(n.invest)) <> cycle_label(m)
      }
    _, _, _, Ok(d), Ok(job) -> {
      let work =
        device_name(d) <> " · " <> num(grid.dots(job.left)) <> " dots left"
      case own {
        True -> work <> "\n" <> stats
        False -> title <> "\n" <> work
      }
    }
    _, _, _, _, _ ->
      case list.find(b.projects, fn(p) { p.junction && p.to == id }) {
        Ok(job) if !own -> {
          let queued = case dict.get(b.tech.funding, id) {
            Ok(d) -> " · " <> device_name(d) <> " queued"
            Error(_) -> ""
          }
          title <> "\nBuilding " <> num(grid.progress(job)) <> "%" <> queued
        }
        Ok(job) ->
          "Building · "
          <> progress_label(m, job)
          <> "\nTap to queue a power order"
        Error(_) -> title <> " · " <> local <> "\n" <> stats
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
        _, Ok(p) -> "Conduit · " <> progress_label(m, p)
        Ok(l), _ -> {
          let cut = grid.stopped(m, l)
          let pressure = push(m, l)
          case grid.paused(b, l) {
            True -> "Switched off · " <> energy(grid.width_of(b, l)) <> " slots"
            False ->
              "Push "
              <> energy(pressure.amount)
              <> " · Flow "
              <> energy(int.absolute_value(grid.current(m, l)))
              <> case cut {
                0 -> cycle_label(m)
                _ -> " · Blocked " <> energy(cut)
              }
              <> case pressure.overflow {
                0 ->
                  "\nNo overflow · " <> energy(grid.width_of(b, l)) <> " slots"
                extra -> "\nOverflow " <> energy(extra) <> " · 10% to capacity"
              }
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
          let kind = case q.junction {
            True -> "Junction"
            False -> "Connect"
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
            [] -> estimate(m, q)
            _ -> "Enemy wall"
          }
          <> caution
        }
        Error(reason) -> reason
      }
    _, grid.Linking(_) -> "Tap a friendly node to connect."
    _, grid.Idle -> {
      let active =
        list.filter(b.projects, fn(p) {
          grid.node(b, p.from).owner == grid.active(m)
          && p.left > 0
          && !{ p.from == p.to && grid.pending(b, p.from) }
        })
      let modes =
        b.tech.modes
        |> set.to_list
        |> list.filter(fn(p) { grid.node(b, p.0).owner == grid.active(m) })
        |> list.length
      case active, dict.size(b.nodes) {
        _, _ if modes > 0 -> {
          let automatic =
            b.tech.modes
            |> set.to_list
            |> list.filter(fn(pair) {
              grid.node(b, pair.0).owner == grid.active(m)
              && grid.boost(m, pair.0, pair.1) > 0
            })
            |> list.length
          case automatic == modes {
            True -> "Boost active · Auto restart"
            False -> "Upgrading " <> num(modes) <> " · Select to stop"
          }
        }
        [p], _ -> {
          let name = case grid.line(b, p.from, p.to) {
            Ok(_) if p.junction ->
              case dict.get(b.tech.funding, p.to) {
                Ok(d) -> "Junction → " <> device_name(d)
                _ -> "Junction"
              }
            Ok(_) -> "Conduit"
            _ ->
              case dict.get(b.tech.funding, p.to) {
                Ok(d) -> device_name(d)
                _ -> "Node"
              }
          }
          name <> " · " <> progress_label(m, p)
        }
        [_, _, ..], _ ->
          num(list.length(active))
          <> " builds sharing power\n10 dots = 1 energy"
        [], 2 -> "Drag from your core or + to build a junction."
        _, _ -> "Tap to inspect · Hold to upgrade · Drag to build"
      }
    }
  }
}
