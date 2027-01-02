//// Grid is a local two-player match. The start-of-turn board supplies the
//// entire turn. A plan records provisional spending until handoff.

import games/grid/power.{type Circuit}
import gleam/dict.{type Dict}
import gleam/float
import gleam/int
import gleam/list
import gleam/option.{type Option, None, Some}
import gleam/order
import gleam/result
import gleam/set.{type Set}

pub const width = 960

pub const height = 720

/// Energy uses hundredths so shield costs can spend part of a dot.
pub const unit = 100

/// Ten dots carry one energy unit.
pub const dot_energy = 10

/// Dots still needed for a bill, including any fractional last payment.
pub fn dots(energy: Int) -> Int {
  { energy + dot_energy - 1 } / dot_energy
}

/// Base storage of an accumulator, in hundredths of an energy unit.
pub const storage_limit = 200

// Match the simulation's continuous pricing. Work stays on the site across
// conversions. Evaluate total investment once so partial payments survive.
fn log2(x: Float) -> Float {
  let assert Ok(n) = float.logarithm(x)
  let assert Ok(d) = float.logarithm(2.0)
  n /. d
}

/// The first four units cost six energy. Each equal gain doubles the bill.
pub fn gain(invest: Int) -> Int {
  float.round(400.0 *. log2(1.0 +. int.to_float(invest) /. 600.0))
}

/// Only cores produce power, starting at four energy each cycle.
pub fn production(invest: Int) -> Int {
  400 + gain(invest)
}

pub const spacing = 108

pub const margin = 52

pub type Side {
  Teal
  Pink
}

/// Continuous field coordinates rounded to one logical pixel.
pub type Point {
  Point(x: Int, y: Int)
}

pub type Node {
  Node(id: Int, owner: Side, at: Point, invest: Int)
}

/// Endpoints keep their original order even if the current reverses.
pub type Link {
  Link(a: Int, b: Int, rating: Int)
}

/// Work persists as built infrastructure until the route is finished.
/// The source is always the node that the player pulled from.
pub type Project {
  Project(from: Int, to: Int, total: Int, left: Int, junction: Bool)
}

/// Only accumulators store energy between deliveries.
pub type Device {
  Shooter
  Shield
  Accumulator
}

/// A single tap orders a fixed spend. Hold gestures have no fixed cost.
pub fn device_cost(device: Device) -> Int {
  case device {
    Shooter -> 300
    Shield | Accumulator -> 200
  }
}

pub const interception = 3

/// Payment totals. The field stores its remaining interception budget
/// in thirds of a hundredth, so even a partial hit can shorten it.
pub type Skills {
  Skills(attack: Int, barrier: Int, bank: Int)
}

/// A new junction has no equipment or charge.
pub fn empty_skills() -> Skills {
  Skills(0, 0, 0)
}

/// Commit only energy delivered to this particular capability.
pub fn invest(s: Skills, device: Device, paid: Int) -> Skills {
  case device {
    Shooter -> Skills(..s, attack: s.attack + paid)
    Shield -> Skills(..s, barrier: s.barrier + paid * interception)
    Accumulator -> Skills(..s, bank: s.bank + paid)
  }
}

/// One standard payment for an illustration or fixture.
pub fn trained(kind: Device) -> Skills {
  invest(empty_skills(), kind, device_cost(kind))
}

/// Permanent work and current shield charge at a site.
pub fn skills(b: Board, id: Int) -> Skills {
  let s = result.unwrap(dict.get(b.devices, id), empty_skills())
  Skills(..s, barrier: int.max(0, s.barrier - owed(b, id)))
}

/// Every forty extra units of reach double the next equal bill.
pub fn reach(b: Board, id: Int) -> Int {
  float.round(
    40.0 *. log2(1.0 +. 31.0 *. int.to_float(skills(b, id).attack) /. 300.0),
  )
}

/// Both ends of the wall shrink as it spends its charge.
pub fn span(b: Board, id: Int) -> Int {
  let assert Ok(scale) = float.power(2.0, 2.5)
  float.round(
    40.0
    *. log2(
      1.0 +. { scale -. 1.0 } *. int.to_float(skills(b, id).barrier) /. 600.0,
    ),
  )
}

/// Distance towards the opponent is positive in either seat.
pub fn forward(side: Side) -> Int {
  case side {
    Teal -> 1
    Pink -> -1
  }
}

/// One endpoint on a wall counts on its front half only. Compare the
/// exact intersection before rounding the height for the display.
pub fn wall_hit(board: Board, g: Node, a: Point, b: Point) -> Option(Point) {
  let sign = forward(g.owner)
  let dx = b.x - a.x
  let h = { a.y - g.at.y } * dx + { g.at.x - a.x } * { b.y - a.y }
  case
    { { a.x - g.at.x } * sign > 0 } != { { b.x - g.at.x } * sign > 0 }
    && span(board, g.id) > 0
    && int.absolute_value(h) <= span(board, g.id) * int.absolute_value(dx)
  {
    True -> Some(Point(g.at.x, g.at.y + h / dx))
    False -> None
  }
}

pub const core_hp = 60

pub const shot_cost = 100

pub const block_cost = 125

pub const junction_hp = 5

/// Hits a fully repaired site can take.
pub fn max_hp(n: Node) -> Int {
  case core(n.id) {
    True -> core_hp
    False -> junction_hp + { gain(n.invest) / 2 + 99 } / 100
  }
}

/// Remaining hits before losing a core or a junction.
pub fn health(board: Board, id: Int) -> Int {
  let total = max_hp(node(board, id))
  int.max(0, total - result.unwrap(dict.get(board.damage, id), 0))
}

pub type Board {
  Board(
    nodes: Dict(Int, Node),
    links: List(Link),
    projects: List(Project),
    paused: Set(#(Int, Int)),
    offline: Set(Side),
    charge: Dict(Int, Int),
    devices: Dict(Int, Skills),
    damage: Dict(Int, Int),
    // Energy delivered per cycle or turn, in hundredths.
    feed: Dict(Int, Int),
    // Shield reset cost, in thirds of a hundredth.
    debt: Dict(Int, Int),
    tech: Tech,
  )
}

/// Node IDs key device state. A pair of identical endpoints means a node.
pub type Tech {
  Tech(
    modes: Set(#(Int, Int)),
    fractions: Dict(#(Int, Int), Int),
    growth_carry: Dict(#(Int, Int), Int),
    priority: Dict(Int, Int),
    headings: Dict(Int, Int),
    work: Dict(Int, Int),
    aim: Dict(Int, Int),
    powered: Set(Int),
    funding: Dict(Int, Device),
  )
}

/// New networks have no active work.
pub fn tech() -> Tech {
  Tech(
    set.new(),
    dict.new(),
    dict.new(),
    dict.new(),
    dict.new(),
    dict.new(),
    dict.new(),
    set.new(),
    dict.new(),
  )
}

/// Canonical key for either direction of a supply line.
pub fn key(a: Int, b: Int) -> #(Int, Int) {
  #(int.min(a, b), int.max(a, b))
}

/// Upgrade mode stays on until explicitly stopped.
pub fn upgrading(b: Board, a: Int, z: Int) -> Bool {
  set.contains(b.tech.modes, key(a, z))
}

/// Capacity includes the fractional speed gain between whole dot slots.
pub fn width_of(b: Board, l: Link) -> Int {
  let paid = result.unwrap(dict.get(b.tech.fractions, key(l.a, l.b)), 0)
  case paid {
    0 -> l.rating * unit
    _ -> {
      let cost = slot_price(line_price(b, l), l.rating)
      let assert Ok(ratio) = float.square_root(2.0)
      let fraction =
        2.0
        *. log2(
          1.0 +. { ratio -. 1.0 } *. int.to_float(paid) /. int.to_float(cost),
        )
      l.rating * unit + int.min(99, float.round(100.0 *. fraction))
    }
  }
}

fn line_price(b: Board, l: Link) -> Int {
  price(node(b, l.a).at, node(b, l.b).at, False)
}

// An extra slot costs twice as much for each two slots already added.
fn slot_price(base: Int, rating: Int) -> Int {
  let assert Ok(multiplier) = float.power(2.0, int.to_float(rating - 1) /. 2.0)
  float.round(int.to_float(base) *. multiplier)
}

fn widen(base: Int, rating: Int, paid: Int) -> #(Int, Int) {
  let cost = slot_price(base, rating)
  case paid >= cost {
    True -> widen(base, rating + 1, paid - cost)
    False -> #(rating, paid)
  }
}

/// Opposite supply lines meet away from their endpoints. A live crossing
/// uses one lane and one real unit of generation on each side this turn.
pub type Crossing {
  Crossing(at: Point, teal: Link, pink: Link, live: Bool)
}

pub type Supply {
  Supply(
    teal: Circuit,
    pink: Circuit,
    crossings: List(Crossing),
    lost: Dict(Link, Int),
  )
}

/// Offered power and excess before any actual work draws energy.
pub type Push {
  Push(amount: Int, overflow: Int)
}

pub type Plan {
  Plan(
    board: Board,
    net: Circuit,
    supply: Supply,
    // Work before this turn's allocation. A second pull shares the same supply.
    orders: List(Project),
    transit: Option(Transit),
    pushes: Dict(#(Int, Int), Push),
  )
}

/// Local turn result after hostile walls, kept provisional for undo.
pub type Transit {
  Transit(
    deliveries: power.Deliveries,
    balances: Dict(Int, Int),
    debt: Dict(Int, Int),
  )
}

pub type Panel {
  Default
  Targeting
  ConfirmDestroy
}

pub type Selection {
  Idle
  Focus(Int)
  Linking(Int)
  Wire(Int, Int)
  Clash(Int)
  Aim(Point)
  Pulling(Int, Point)
}

/// Read-only telemetry accompanying an authoritative live snapshot.
pub type Telemetry {
  Telemetry(
    values: Dict(Int, Int),
    flows: Dict(#(Int, Int), Int),
    slots: Dict(#(Int, Int), Int),
    stopped: Dict(#(Int, Int), Int),
    absorbed: Dict(Int, Int),
    cycle_seconds: Int,
    boosts: Dict(#(Int, Int), Int),
    pushes: Dict(#(Int, Int), Push),
    locked: Bool,
  )
}

/// One captured pointer. Screen coordinates keep the fields upright.
pub type Press {
  Press(
    token: Int,
    id: Int,
    site: Int,
    x: Int,
    y: Int,
    touch: Bool,
    origin: Point,
    bounds: Point,
    held: Bool,
    dragging: Bool,
    command: String,
    renewed: Int,
  )
}

pub type Model {
  Model(
    start: Board,
    turn: Int,
    plan: Plan,
    undo: List(Plan),
    selected: Selection,
    panel: Panel,
    menu_open: Bool,
    feedback: String,
    rules_open: Bool,
    confirming: Bool,
    live: Option(Telemetry),
    press: Option(Press),
  )
}

pub type Msg {
  Tray
  TapTray
  Drag(Point)
  Drop(Point)
  Stretch(Int, Point)
  Release(Int, Point)
  Nudge(Int, Int)
  Cancel
  Pick(Int)
  PickLink(Int, Int)
  InspectClash(Int)
  ToggleLine(Int, Int)
  ToggleMenu
  BeginLink
  Show(Panel)
  Destroy
  Boost
  CheckUpgrade(Bool)
  Install(Device)
  StopFunding
  Pressed(Press)
  Motion(Int, Int, Int, Point, String)
  Lift(Int, Point)
  Lost(Int)
  Dwell(Int)
  Undo
  EndTurn
  ToggleRules
  ConfirmRestart(Bool)
  Restart
}

/// Live rates use the simulation clock supplied with each frame.
pub fn cycle_seconds(m: Model) -> Int {
  case m.live {
    Some(data) -> data.cycle_seconds
    None -> 0
  }
}

/// A core boost restarts production at its target output.
pub fn boost(m: Model, a: Int, b: Int) -> Int {
  case m.live {
    Some(data) -> result.unwrap(dict.get(data.boosts, key(a, b)), 0)
    None -> 0
  }
}

/// Teal starts. Victory leaves the winning player on turn.
pub fn active(model: Model) -> Side {
  case model.turn % 2 {
    1 -> Teal
    _ -> Pink
  }
}

/// Only the two home cores generate power.
pub fn core(id: Int) -> Bool {
  id == 0 || id == 1
}

/// Look up an endpoint. Removing another node preserves its ID.
pub fn node(board: Board, id: Int) -> Node {
  let assert Ok(n) = dict.get(board.nodes, id)
  n
}

/// Return the line independent of which endpoint was selected first.
pub fn line(board: Board, a: Int, b: Int) -> Result(Link, Nil) {
  list.find(board.links, fn(l) {
    { l.a == a && l.b == b } || { l.a == b && l.b == a }
  })
}

/// The match ends when a core runs out of health.
pub fn won(board: Board) -> Bool {
  health(board, 0) == 0 || health(board, 1) == 0
}

/// Every project occupies one undirected route, including while upgrading.
pub fn project(board: Board, a: Int, b: Int) -> Result(Project, Nil) {
  list.find(board.projects, fn(p) {
    { p.from == a && p.to == b } || { p.from == b && p.to == a }
  })
}

/// A junction cannot participate until its first line is finished.
pub fn pending(board: Board, id: Int) -> Bool {
  list.any(board.projects, fn(p) { p.junction && p.to == id })
}

/// The two ends must be friendly for a line to carry a single polarity.
pub fn owner(board: Board, l: Link) -> Option(Side) {
  let side = node(board, l.a).owner
  case side == node(board, l.b).owner {
    True -> Some(side)
    False -> None
  }
}

fn cross(a: Point, b: Point, c: Point) -> Int {
  { b.x - a.x } * { c.y - a.y } - { b.y - a.y } * { c.x - a.x }
}

/// Strict segment intersection. Touching a node or running alongside a
/// line does not count. The renderer uses these same straight segments.
pub fn intersection(a: Point, b: Point, c: Point, d: Point) -> Option(Point) {
  let ab_c = cross(a, b, c)
  let ab_d = cross(a, b, d)
  let cd_a = cross(c, d, a)
  let cd_b = cross(c, d, b)
  case ab_c * ab_d < 0 && cd_a * cd_b < 0 {
    False -> None
    True -> {
      let t = int.to_float(cd_a) /. int.to_float(cd_a - cd_b)
      Some(Point(
        a.x + float.round(int.to_float(b.x - a.x) *. t),
        a.y + float.round(int.to_float(b.y - a.y) *. t),
      ))
    }
  }
}

/// Switching a line off isolates it and prevents power loss at crossings.
pub fn paused(board: Board, l: Link) -> Bool {
  set.contains(board.paused, #(l.a, l.b))
}

fn usable(board: Board, l: Link, lost: Dict(Link, Int)) -> Int {
  case closed(board, l), dict.get(lost, l) {
    True, _ -> 0
    _, Ok(n) -> width_of(board, l) - n * unit
    _, _ -> width_of(board, l)
  }
}

/// Capacity remaining after the turn's cancellations, before player orders.
pub fn capacity(model: Model, l: Link) -> Int {
  usable(model.plan.board, l, model.plan.supply.lost)
}

fn closed(board: Board, l: Link) -> Bool {
  paused(board, l) || project(board, l.a, l.b) != Error(Nil)
}

// During installation the site is a load. It cannot serve as a relay.
fn conduit(board: Board, net: Circuit, l: Link, cap: Int) -> Circuit {
  case disabled(board, l.a), disabled(board, l.b) {
    True, True -> net
    True, _ -> power.link(net, l.b, l.a, cap, False)
    _, True -> power.link(net, l.a, l.b, cap, False)
    _, _ -> power.link(net, l.a, l.b, cap, True)
  }
}

fn network(board: Board, side: Side) -> Circuit {
  let own = fn(id) { node(board, id).owner == side }
  let net =
    dict.fold(board.nodes, dict.new(), fn(net, id, n) {
      case core(id) && own(id) {
        True -> {
          let output = production(n.invest)
          let powered = power.generate(net, id, output)
          // A core upgrade consumes this cycle before any external load.
          case set.contains(board.offline, side) {
            True -> power.draw(powered, [id], output).0
            False -> powered
          }
        }
        False -> net
      }
    })
  use net, l <- list.fold(board.links, net)
  let rating = width_of(board, l)
  case closed(board, l) || rating == 0, own(l.a), own(l.b) {
    True, _, _ -> net
    _, True, True -> conduit(board, net, l, rating)
    _, _, _ -> net
  }
}

fn lose(lost: Dict(Link, Int), l: Link) -> Dict(Link, Int) {
  dict.upsert(lost, l, fn(n) {
    case n {
      Some(n) -> n + 1
      None -> 1
    }
  })
}

fn resolve_crossing(s: Supply, t: Link, p: Link, at: Point) -> Supply {
  case
    power.intercept(s.teal, t.a, t.b, unit),
    power.intercept(s.pink, p.a, p.b, unit)
  {
    Ok(teal), Ok(pink) ->
      Supply(
        teal,
        pink,
        [Crossing(at, t, p, True), ..s.crossings],
        s.lost |> lose(t) |> lose(p),
      )
    _, _ -> Supply(..s, crossings: [Crossing(at, t, p, False), ..s.crossings])
  }
}

// Work from the oldest pair to the newest. A lane or unit committed to
// one crossing cannot also cancel power at a later crossing.
fn resolve(board: Board) -> Supply {
  let initial =
    Supply(network(board, Teal), network(board, Pink), [], dict.new())
  let lines = list.filter(board.links, fn(l) { l.rating > 0 })
  let teal = list.filter(lines, fn(l) { owner(board, l) == Some(Teal) })
  let pink = list.filter(lines, fn(l) { owner(board, l) == Some(Pink) })

  let s =
    list.fold_right(teal, initial, fn(s, t) {
      use s, p <- list.fold_right(pink, s)
      case
        intersection(
          node(board, t.a).at,
          node(board, t.b).at,
          node(board, p.a).at,
          node(board, p.b).at,
        )
      {
        None -> s
        Some(at) -> resolve_crossing(s, t, p, at)
      }
    })
  Supply(..s, crossings: list.reverse(s.crossings))
}

fn team(s: Supply, side: Side) -> Circuit {
  case side {
    Teal -> s.teal
    Pink -> s.pink
  }
}

/// Supply remaining after the opposing currents meet.
pub fn circuit(board: Board, side: Side) -> Circuit {
  team(resolve(board), side)
}

/// Return the side's own conduit at a crossing.
pub fn crossing_line(c: Crossing, side: Side) -> Link {
  case side {
    Teal -> c.teal
    Pink -> c.pink
  }
}

/// A preview marks the intersections before a player commits the work.
pub fn crossings_ahead(model: Model, q: Proposal) -> List(Point) {
  let board = model.plan.board
  let side = active(model)
  let supply_line = q.junction || node(board, q.to).owner == side
  let from = node(board, q.from).at
  use l <- list.filter_map(board.links)
  case supply_line && !paused(board, l), owner(board, l) {
    True, Some(other) if side != other ->
      case intersection(from, q.at, node(board, l.a).at, node(board, l.b).at) {
        Some(at) -> Ok(at)
        None -> Error(Nil)
      }
    _, _ -> Error(Nil)
  }
}

/// The core diverts production into itself while upgrading.
pub fn offline(model: Model, side: Side) -> Bool {
  set.contains(model.plan.board.offline, side)
}

/// The core's actual production before crossing losses.
pub fn output(model: Model, side: Side) -> Int {
  let board = model.plan.board
  use total, id, n <- dict.fold(board.nodes, 0)
  case core(id) && n.owner == side && !offline(model, side) {
    True -> total + production(n.invest)
    False -> total
  }
}

// Only a completed accumulator can supply another load.
fn budget(board: Board, side: Side, supply: Supply) -> Circuit {
  let charge =
    dict.filter(board.charge, fn(id, amount) {
      amount > 0 && node(board, id).owner == side && battery(board, id)
    })
  power.with_charge(team(supply, side), charge)
}

fn disabled(b: Board, id: Int) -> Bool {
  upgrading(b, id, id) || project(b, id, id) != Error(Nil)
}

fn installed(board: Board, id: Int) -> Bool {
  dict.has_key(board.devices, id) && !disabled(board, id)
}

fn battery(b: Board, id: Int) -> Bool {
  skills(b, id).bank > 0 && !disabled(b, id)
}

/// Storage capacity is independent of the current balance.
pub fn storage_size(board: Board, id: Int) -> Int {
  let assert Ok(scale) = float.square_root(2.0)
  float.round(
    400.0
    *. log2(
      1.0 +. { scale -. 1.0 } *. int.to_float(skills(board, id).bank) /. 200.0,
    ),
  )
}

fn storage(board: Board, id: Int) -> Int {
  int.min(
    storage_size(board, id),
    dict.get(board.charge, id) |> result.unwrap(0),
  )
}

/// Energy still in this capacitor after the current turn's orders.
pub fn stored(model: Model, id: Int) -> Int {
  case model.live {
    Some(_) -> storage(model.plan.board, id)
    None -> reserve(model.plan, active(model), id)
  }
}

fn reserve(plan: Plan, side: Side, id: Int) -> Int {
  let board = plan.board
  case battery(board, id) && node(board, id).owner == side {
    True -> dict.get(power.charges(plan.net), id) |> result.unwrap(0)
    False -> storage(board, id)
  }
}

/// Signed flow delivered along a line after interceptions.
pub fn current(model: Model, l: Link) -> Int {
  case model.live, model.plan.transit {
    Some(data), _ -> dict.get(data.flows, #(l.a, l.b)) |> result.unwrap(0)
    None, Some(t) ->
      dict.get(t.deliveries.flows, #(l.a, l.b))
      |> result.lazy_unwrap(fn() { local_current(model.plan, active(model), l) })
    None, None -> local_current(model.plan, active(model), l)
  }
}

fn intercepted(model: Model, l: Link) -> Int {
  let key = #(l.a, l.b)
  case model.live, model.plan.transit {
    Some(data), _ -> dict.get(data.stopped, key) |> result.unwrap(0)
    None, Some(t) -> dict.get(t.deliveries.stopped, key) |> result.unwrap(0)
    _, _ -> 0
  }
}

/// Actual energy absorbed by hostile walls on this conduit, in hundredths.
pub fn stopped(model: Model, l: Link) -> Int {
  int.absolute_value(intercepted(model, l))
}

/// Energy stopped on the feeds leading directly to a node.
pub fn lost_input(model: Model, id: Int) -> Int {
  list.fold(model.plan.board.links, 0, fn(sum, l) {
    case l.a == id, l.b == id {
      True, _ -> sum + int.max(0, 0 - intercepted(model, l))
      _, True -> sum + int.max(0, intercepted(model, l))
      _, _ -> sum
    }
  })
}

/// Total hostile power stopped across the entire wall during a cycle.
pub fn absorbed(model: Model, id: Int) -> Int {
  let board = model.plan.board
  case model.live, model.plan.transit {
    Some(data), _ -> dict.get(data.absorbed, id) |> result.unwrap(0)
    None, Some(t) ->
      int.max(0, result.unwrap(dict.get(t.debt, id), 0) - owed(board, id))
    _, _ -> 0
  }
}

fn local_current(plan: Plan, active_side: Side, l: Link) -> Int {
  case owner(plan.board, l) {
    Some(side) -> {
      let net = case side == active_side {
        True -> plan.net
        False -> team(plan.supply, side)
      }
      let cap = usable(plan.board, l, plan.supply.lost)
      case project(plan.board, l.a, l.a), project(plan.board, l.b, l.b) {
        Ok(_), Ok(_) -> 0
        Ok(_), _ -> power.capacity(net, l.b, l.a) - cap
        _, _ -> cap - power.capacity(net, l.a, l.b)
      }
    }
    None -> 0
  }
}

/// Drawing here is an alternative to drawing elsewhere. These amounts
/// share the same core and capacitors and are never added together.
pub fn available(model: Model, id: Int) -> Int {
  case model.live {
    Some(data) -> dict.get(data.values, id) |> result.unwrap(0)
    None -> local_available(model, id)
  }
}

fn local_available(model: Model, id: Int) -> Int {
  let board = model.plan.board
  let n = node(board, id)
  case pending(board, id) {
    True -> 0
    False ->
      case active(model) == n.owner {
        True -> power.available(model.plan.net, id)
        False -> power.available(budget(board, n.owner, model.plan.supply), id)
      }
  }
}

/// A non-committing draw highlights the route and saturated cut to a target.
pub type Delivery {
  Delivery(target: Int, amount: Int, net: Circuit, reachable: Set(Int))
}

/// Preview delivering all remaining supply that can reach a target.
pub fn delivery(model: Model, id: Int) -> Delivery {
  let net = model.plan.net
  let #(after, amount) = power.draw(net, [id], power.remaining(net))
  Delivery(id, amount, after, power.reachable(after))
}

/// Extra flow along this line if the selected node takes all it can.
pub fn routed(model: Model, d: Delivery, l: Link) -> Int {
  power.capacity(model.plan.net, l.a, l.b) - power.capacity(d.net, l.a, l.b)
}

/// A line separating still-powered nodes from a saturated delivery route.
pub fn bottleneck(model: Model, d: Delivery, l: Link) -> Bool {
  let in_a = set.contains(d.reachable, l.a)
  let in_b = set.contains(d.reachable, l.b)
  let other = case in_a {
    True -> l.b
    False -> l.a
  }
  in_a != in_b
  && capacity(model, l) > 0
  && {
    other == d.target || { online(model, other) && routed(model, d, l) != 0 }
  }
}

// Construction and charging obey the same sharing and routing rules.
type Load {
  Load(from: Int, left: Int)
}

// Raise all reachable projects by the same amount. If a shared route
// prevents a full pass, retry from the unchanged circuit with a smaller
// increment. At one dot, order breaks an indivisible tie.
fn distribute(
  net: Circuit,
  jobs: List(Load),
  ready: fn(Load) -> Bool,
  step: Int,
) -> #(Circuit, List(Load)) {
  let #(#(after, limited), updated) =
    list.map_fold(jobs, #(net, False), fn(acc, p) {
      let #(flow, limited) = acc
      case ready(p) {
        False -> #(acc, p)
        True -> {
          let demand = int.min(step, p.left)
          let #(flow, amount) = power.draw(flow, [p.from], demand)
          #(
            #(flow, limited || amount < demand),
            Load(..p, left: p.left - amount),
          )
        }
      }
    })
  case limited && step > dot_energy {
    True ->
      distribute(
        net,
        jobs,
        ready,
        int.max(dot_energy, step / { 2 * dot_energy } * dot_energy),
      )
    False -> #(after, updated)
  }
}

// Completed and bottlenecked sites give up their share to the rest.
fn split_power(net: Circuit, jobs: List(Load)) -> #(Circuit, List(Load)) {
  let reachable = power.reachable(net)
  let ready = fn(p: Load) { p.left > 0 && set.contains(reachable, p.from) }
  case list.length(list.filter(jobs, ready)) {
    0 -> #(net, jobs)
    count -> {
      let step =
        int.max(
          dot_energy,
          power.remaining(net) / count / dot_energy * dot_energy,
        )
      let #(net, jobs) = distribute(net, jobs, ready, step)
      split_power(net, jobs)
    }
  }
}

// Use a single fair allocation for every active consumer. Only idle
// accumulators wait for surplus.
fn share(
  board: Board,
  side: Side,
  net: Circuit,
  jobs: List(Project),
) -> #(Circuit, List(Project), Dict(Int, Int)) {
  let builds =
    list.map(jobs, fn(p) {
      Load(p.from, case node(board, p.from).owner == side {
        True -> p.left
        False -> 0
      })
    })
  let devices =
    dict.keys(board.devices)
    |> list.sort(int.compare)
    |> list.filter_map(fn(id) {
      let n = node(board, id)
      case
        n.owner == side && installed(board, id) && skills(board, id).attack > 0
      {
        True ->
          case target(board, n) {
            Some(_) -> Ok(Load(id, power.remaining(net)))
            None -> Error(Nil)
          }
        False -> Error(Nil)
      }
    })
  let #(net, unpaid) = split_power(net, list.append(builds, devices))
  let #(work, rest) = list.split(unpaid, list.length(jobs))
  let updated =
    list.map2(jobs, work, fn(p, load) {
      case node(board, p.from).owner == side {
        True -> Project(..p, left: load.left)
        False -> p
      }
    })
  let feed =
    list.map2(devices, rest, fn(d, after) { #(d.from, d.left - after.left) })
    |> dict.from_list
  #(net, updated, feed)
}

fn order(q: Proposal) -> Project {
  Project(q.from, q.to, q.cost, q.cost, q.junction)
}

/// Predict the finish under the current routes, sharing with earlier work.
/// Count stored energy only once. Zero means the route needs more supply.
pub fn turns(model: Model, q: Proposal) -> Int {
  let side = active(model)
  let board = model.plan.board
  let net = budget(board, side, model.plan.supply)
  let jobs =
    list.filter(model.plan.orders, fn(p) { node(board, p.from).owner == side })
  estimate(board, side, net, list.append(jobs, [order(q)]), 1)
}

fn estimate(
  board: Board,
  side: Side,
  net: Circuit,
  jobs: List(Project),
  turn: Int,
) -> Int {
  let no_devices = dict.size(board.devices) == 0
  case jobs {
    [last] if no_devices && last.from < 2 -> {
      let first = power.available(net, last.from)
      let fresh = power.available(power.with_charge(net, dict.new()), last.from)
      case first >= last.left, fresh {
        True, _ -> turn
        _, 0 -> 0
        _, _ -> turn + { last.left - first + fresh - 1 } / fresh
      }
    }
    _ -> {
      let #(spent, after, _) = share(board, side, net, jobs)
      let stalled =
        list.all(list.zip(jobs, after), fn(pair) {
          let #(before, current) = pair
          before.left == current.left
          || upgrading(board, before.from, before.to)
        })
      case list.last(after), stalled {
        Ok(p), False if p.left > 0 -> {
          let grown = grow_lines(board, pushes(board, side))
          let next = team(resolve(grown), side)
          estimate(
            grown,
            side,
            power.with_charge(next, power.charges(spent)),
            list.map2(jobs, after, fn(before, current) {
              case upgrading(board, before.from, before.to) {
                True -> before
                False -> current
              }
            })
              |> list.filter(fn(job) { job.left > 0 }),
            turn + 1,
          )
        }
        _, True -> 0
        _, _ -> turn
      }
    }
  }
}

// Pressure is independent of spending. Each wave pools incoming power,
// splits it between the remaining exits and retires each visited line.
fn pushes(board: Board, side: Side) -> Dict(#(Int, Int), Push) {
  let home = case side {
    Teal -> 0
    Pink -> 1
  }
  case set.contains(board.offline, side) {
    True -> dict.new()
    False -> {
      let open =
        list.filter(board.links, fn(l) {
          l.rating > 0 && !closed(board, l) && owner(board, l) == Some(side)
        })
      let input =
        dict.from_list([#(home, production(node(board, home).invest))])
      wave(board, open, input, dict.new())
    }
  }
}

fn add_power(amounts: Dict(Int, Int), id: Int, amount: Int) -> Dict(Int, Int) {
  let before = result.unwrap(dict.get(amounts, id), 0)
  dict.insert(amounts, id, before + amount)
}

fn wave(
  board: Board,
  open: List(Link),
  incoming: Dict(Int, Int),
  result: Dict(#(Int, Int), Push),
) -> Dict(#(Int, Int), Push) {
  let #(front, rest) =
    list.partition(open, fn(l) {
      dict.has_key(incoming, l.a) || dict.has_key(incoming, l.b)
    })
  case front {
    [] -> result
    _ -> {
      let exits =
        list.fold(front, dict.new(), fn(out, l) {
          out |> add_power(l.a, 1) |> add_power(l.b, 1)
        })
      let share = fn(id) {
        result.unwrap(dict.get(incoming, id), 0)
        / result.unwrap(dict.get(exits, id), 1)
      }
      let #(next, result) =
        list.fold(front, #(dict.new(), result), fn(acc, l) {
          let #(next, result) = acc
          let diff = share(l.a) - share(l.b)
          let to = case diff > 0 {
            True -> l.b
            False -> l.a
          }
          let amount = int.absolute_value(diff)
          let sent = int.min(amount, width_of(board, l))
          let next = case sent > 0 {
            True -> add_power(next, to, sent)
            False -> next
          }
          #(
            next,
            dict.insert(result, key(l.a, l.b), Push(amount, amount - sent)),
          )
        })
      wave(board, rest, next, result)
    }
  }
}

/// Reserve crossing costs, then share energy among work and active devices.
pub fn fresh(board: Board, side: Side) -> Plan {
  let supply = resolve(board)
  allocate(board, side, supply)
}

fn allocate(board: Board, side: Side, supply: Supply) -> Plan {
  let net = budget(board, side, supply)
  // A mode can take as much as the entire supply. It enters the same
  // allocation as construction, then expires at handoff and is recalculated.
  let jobs = real_orders(board, board.projects)
  let amount = power.remaining(net)
  let upgrades =
    set.to_list(board.tech.modes)
    |> list.map(fn(pair) { pair.0 })
    |> list.sort(int.compare)
    |> list.filter_map(fn(id) {
      case !core(id) && node(board, id).owner == side {
        False -> Error(Nil)
        True -> Ok(Project(id, id, amount, amount, False))
      }
    })
  let board = Board(..board, projects: list.append(jobs, upgrades))
  let #(net, projects, feed) = case won(board) {
    True -> #(net, board.projects, dict.new())
    False -> share(board, side, net, board.projects)
  }
  let plan =
    Plan(
      Board(..board, projects:, feed:),
      net,
      supply,
      board.projects,
      None,
      pushes(board, side),
    )
  apply_walls(plan, side)
}

fn start_turn(board: Board, turn: Int, rules: Bool) -> Model {
  let side = case turn % 2 {
    1 -> Teal
    _ -> Pink
  }

  Model(
    board,
    turn,
    fresh(board, side),
    [],
    Idle,
    Default,
    False,
    "",
    rules,
    False,
    None,
    None,
  )
}

/// Keep interaction and drag state while replacing authoritative game data.
/// Local routing is used for previews only. No project advances here.
pub fn observe(
  model: Model,
  board: Board,
  side: Side,
  telemetry: Telemetry,
) -> Model {
  let supply = resolve(board)
  let plan =
    Plan(
      board,
      budget(board, side, supply),
      supply,
      board.projects,
      None,
      telemetry.pushes,
    )
  let selected = case model.selected {
    Focus(id) | Pulling(id, _) | Linking(id) ->
      case dict.has_key(board.nodes, id) {
        True -> model.selected
        False -> Idle
      }
    Wire(a, b) ->
      case line(board, a, b) {
        Ok(_) -> model.selected
        Error(_) -> Idle
      }
    Clash(index) if index >= 0 ->
      case index < list.length(supply.crossings) {
        True -> model.selected
        False -> Idle
      }
    _ -> model.selected
  }
  let turn = case side {
    Teal -> 1
    Pink -> 2
  }
  let press = case model.press {
    Some(p) ->
      case !telemetry.locked && dict.has_key(board.nodes, p.site) {
        True -> model.press
        False -> None
      }
    None -> None
  }
  Model(
    ..model,
    start: board,
    turn:,
    plan:,
    selected:,
    press:,
    live: Some(telemetry),
  )
}

/// Each player starts with a single core producing four energy per turn.
pub fn init() -> Model {
  let board =
    Board(
      dict.from_list([
        #(0, Node(0, Teal, Point(114, 360), 0)),
        #(1, Node(1, Pink, Point(846, 360), 0)),
      ]),
      [],
      [],
      set.new(),
      set.new(),
      dict.new(),
      dict.new(),
      dict.new(),
      dict.new(),
      dict.new(),
      tech(),
    )
  start_turn(board, 1, False)
}

/// Squared field distance for spacing and label clearance.
pub fn distance2(a: Point, b: Point) -> Int {
  let x = a.x - b.x
  let y = a.y - b.y
  x * x + y * y
}

/// Only previously completed nodes can issue orders during a powered turn.
pub fn online(model: Model, id: Int) -> Bool {
  case dict.get(model.plan.board.nodes, id) {
    Ok(n) ->
      n.owner == active(model)
      && !pending(model.plan.board, id)
      && !disabled(model.plan.board, id)
    Error(_) -> False
  }
}

/// Construction may tap power provisionally assigned to another project.
pub fn build_power(model: Model, id: Int) -> Int {
  case model.live {
    Some(_) -> available(model, id)
    None ->
      power.available(
        budget(model.plan.board, active(model), model.plan.supply),
        id,
      )
  }
}

/// Work assigned on this turn, after automatic redistribution.
pub fn assigned(model: Model, p: Project) -> Int {
  case
    list.find(model.plan.orders, fn(job) {
      job.from == p.from && job.to == p.to
    })
  {
    Ok(job) -> job.left - p.left
    Error(_) -> 0
  }
}

/// Nodes that can share construction power, even if it is all assigned.
pub fn feeders(model: Model) -> List(Node) {
  let nodes = dict.values(model.plan.board.nodes)
  case model.live {
    Some(_) ->
      list.filter(nodes, fn(n) {
        online(model, n.id) && available(model, n.id) > 0
      })
    None -> {
      let live =
        power.reachable(budget(
          model.plan.board,
          active(model),
          model.plan.supply,
        ))
      list.filter(nodes, fn(n) {
        online(model, n.id) && set.contains(live, n.id)
      })
    }
  }
}

fn distance(a: Point, b: Point) -> Float {
  let assert Ok(d) = float.square_root(int.to_float(distance2(a, b)))
  d
}

/// There is no range limit. The playable field keeps endpoints visible.
fn limit(p: Point) -> Point {
  Point(
    int.clamp(p.x, margin, width - margin),
    int.clamp(p.y, margin, height - margin),
  )
}

fn nearest(model: Model, p: Point) -> Result(Int, String) {
  let sources =
    feeders(model)
    |> list.sort(fn(a, b) {
      case int.compare(distance2(a.at, p), distance2(b.at, p)) {
        order.Eq -> int.compare(a.id, b.id)
        other -> other
      }
    })
  case sources {
    [n, ..] -> Ok(n.id)
    [] -> Error("No powered node can build right now.")
  }
}

/// The drag preview and the committed work order use the same snap point,
/// source and construction cost.
pub type Proposal {
  Proposal(from: Int, to: Int, at: Point, junction: Bool, cost: Int)
}

// Round once per new segment.
fn price(a: Point, b: Point, junction: Bool) -> Int {
  let line = distance(a, b) /. int.to_float(dot_energy)
  let line = float.truncate(float.ceiling(line)) * dot_energy
  case junction {
    True -> line + unit
    False -> line
  }
}

/// Percentage of the length laid so far.
pub fn progress(p: Project) -> Int {
  100 * { p.total - p.left } / p.total
}

fn next_id(board: Board) -> Int {
  // Removing a site can leave a gap in node IDs.
  dict.fold(board.nodes, 0, fn(next, id, _) { int.max(next, id + 1) })
}

fn proposal(
  model: Model,
  a: Int,
  p: Point,
  target: Option(Int),
) -> Result(Proposal, String) {
  let board = model.plan.board
  let source = node(board, a)
  let #(b, at, junction) = case target {
    Some(id) -> #(id, node(board, id).at, False)
    None -> #(next_id(board), p, True)
  }
  case a == b {
    True -> Error("Pull away from the node.")
    _
      if at.x < margin
      || at.x > width - margin
      || at.y < margin
      || at.y > height - margin
    -> Error("Drop inside the field, away from the edge.")
    _ ->
      case online(model, a), line(board, a, b) {
        False, _ -> Error("Pull from one of your online nodes.")
        _, Ok(_) -> Error("Already connected. Conduits widen automatically.")
        True, _ -> {
          let overlaps =
            junction
            && list.any(dict.values(board.nodes), fn(n) {
              distance2(n.at, at) < spacing * spacing
            })
          case
            overlaps,
            pending(board, b),
            !junction && node(board, b).owner != active(model),
            build_power(model, a)
          {
            True, _, _, _ -> Error("Leave more space between nodes.")
            _, True, _, _ ->
              Error("Finish the first conduit before connecting here.")
            _, _, True, _ -> Error("Conduits only connect your nodes.")
            _, _, _, 0 -> Error("No energy can reach this source.")
            _, _, _, _ ->
              Ok(Proposal(a, b, at, junction, price(source.at, at, junction)))
          }
        }
      }
  }
}

/// A pull locks its source. A drop from the tray chooses the closest live one.
pub fn preview(
  model: Model,
  source: Option(Int),
  p: Point,
) -> Result(Proposal, String) {
  case source {
    None ->
      case nearest(model, p) {
        Ok(a) -> proposal(model, a, p, None)
        Error(reason) -> Error(reason)
      }
    Some(a) -> {
      let at = limit(p)
      let target =
        list.find(dict.values(model.plan.board.nodes), fn(n) {
          n.id != a && distance2(n.at, at) <= 52 * 52
        })
      case target {
        Ok(n) -> proposal(model, a, at, Some(n.id))
        Error(_) -> proposal(model, a, at, None)
      }
    }
  }
}

fn select(model: Model, selected: Selection) -> Model {
  Model(..model, selected:, panel: Default, feedback: "")
}

fn reject(model: Model, reason: String) -> Model {
  Model(..model, feedback: reason)
}

fn commit(
  model: Model,
  plan: Plan,
  selection: Selection,
  feedback: String,
) -> Model {
  Model(
    ..model,
    plan:,
    undo: [model.plan, ..model.undo],
    selected: selection,
    panel: Default,
    feedback:,
  )
}

fn build(model: Model, proposal: Result(Proposal, String)) -> Model {
  case proposal {
    Error(reason) -> reject(select(model, Idle), reason)
    Ok(q) -> {
      let board = model.plan.board
      let work = order(q)
      let nodes = case q.junction {
        True ->
          dict.insert(board.nodes, q.to, Node(q.to, active(model), q.at, 0))
        False -> board.nodes
      }
      let l = Link(q.from, q.to, 0)
      let links = [l, ..board.links]
      let next =
        Board(
          ..board,
          nodes:,
          links:,
          projects: list.append(model.plan.orders, [work]),
        )
      let plan = fresh(next, active(model))
      let selected = case q.junction {
        True -> Focus(q.to)
        False -> Wire(l.a, l.b)
      }
      commit(model, plan, selected, "")
    }
  }
}

fn connect(model: Model, a: Int, b: Int) -> Model {
  case a == b {
    True -> select(model, Focus(a))
    False ->
      build(model, proposal(model, a, node(model.plan.board, b).at, Some(b)))
  }
}

/// Count completed friendly junctions reachable before construction.
pub fn connected(model: Model) -> Int {
  let side = active(model)
  let live = power.reachable(team(model.plan.supply, side))
  use total, id, n <- dict.fold(model.start.nodes, 0)
  case !core(id) && n.owner == side && set.contains(live, id) {
    True -> total + 1
    False -> total
  }
}

fn real_orders(b: Board, orders: List(Project)) -> List(Project) {
  list.filter(orders, fn(p) { !upgrading(b, p.from, p.to) })
}

fn unspent(plan: Plan) -> Board {
  Board(..plan.board, projects: real_orders(plan.board, plan.orders))
}

/// Switch lines before placing a new build.
pub fn before_orders(model: Model) -> Bool {
  list.length(unspent(model.plan).projects) == list.length(model.start.projects)
}

/// Any completed friendly site can enter or leave upgrade mode.
pub fn can_upgrade(model: Model, id: Int) -> Bool {
  let b = model.plan.board
  node(b, id).owner == active(model)
  && !pending(b, id)
  && { upgrading(b, id, id) || project(b, id, id) == Error(Nil) }
}

fn mode(model: Model, id: Int, enabled: Bool) -> Model {
  let board = unspent(model.plan)
  let side = active(model)
  let pair = key(id, id)
  case can_upgrade(model, id) && upgrading(board, id, id) != enabled {
    False -> model
    True -> {
      let modes = case enabled {
        True -> set.insert(board.tech.modes, pair)
        False -> set.delete(board.tech.modes, pair)
      }
      let offline = case core(id), enabled {
        True, True -> set.insert(board.offline, side)
        True, False -> set.delete(board.offline, side)
        _, _ -> board.offline
      }
      let work = dict.delete(board.tech.work, id)
      let board =
        Board(..board, tech: Tech(..board.tech, modes:, work:), offline:)
      commit(model, fresh(board, side), Focus(id), "")
    }
  }
}

/// Switches are free before manual orders. Unfinished construction is
/// recalculated, so switching is possible even with no free energy.
pub fn can_switch(model: Model, l: Link) -> Bool {
  let board = model.plan.board
  l.rating > 0
  && project(board, l.a, l.b) == Error(Nil)
  && owner(board, l) == Some(active(model))
  && before_orders(model)
}

fn toggle_line(model: Model, a: Int, b: Int) -> Model {
  case line(model.plan.board, a, b) {
    Error(_) -> model
    Ok(l) ->
      case can_switch(model, l) {
        False ->
          reject(model, "Switch lines before giving orders. Undo to go back.")
        True -> {
          let paused = model.plan.board.paused
          let key = #(l.a, l.b)
          let paused = case set.contains(paused, key) {
            True -> set.delete(paused, key)
            False -> set.insert(paused, key)
          }
          let board = Board(..unspent(model.plan), paused:)
          let plan = fresh(board, active(model))
          commit(model, plan, model.selected, "")
        }
      }
  }
}

fn install(model: Model, id: Int, device: Device) -> Model {
  let b = model.plan.board
  case core(id) || !online(model, id) || build_power(model, id) == 0 {
    True -> reject(model, "Choose a powered, idle junction.")
    False -> {
      let cost = device_cost(device)
      let work = Project(id, id, cost, cost, False)
      let tech =
        Tech(..b.tech, funding: dict.insert(b.tech.funding, id, device))
      let board =
        Board(..b, tech:, projects: list.append(model.plan.orders, [work]))
      let plan = fresh(board, active(model))
      commit(model, plan, Focus(id), "")
    }
  }
}

// Charging only uses unused core output and idle capacity on friendly
// lines. A capacitor cannot recharge a second capacitor.
fn charging_circuit(plan: Plan, side: Side) -> Circuit {
  let core_id = case side {
    Teal -> 0
    Pink -> 1
  }
  let net = power.generate(dict.new(), core_id, power.unspent(plan.net))
  use net, l <- list.fold(plan.board.links, net)
  let spare =
    usable(plan.board, l, plan.supply.lost)
    - int.absolute_value(local_current(plan, side, l))
  case spare > 0 && owner(plan.board, l) == Some(side) {
    True -> conduit(plan.board, net, l, spare)
    False -> net
  }
}

/// Energy delivered to one device per turn or live power cycle.
pub fn feed(board: Board, id: Int) -> Int {
  dict.get(board.feed, id) |> result.unwrap(0)
}

/// Predicted balances at handoff, including any enemy shield expenditure.
pub fn next_charge(model: Model) -> Dict(Int, Int) {
  case model.plan.transit {
    Some(t) -> t.balances
    None -> {
      let side = active(model)
      charging(model.plan, side, charging_circuit(model.plan, side)).1
    }
  }
}

fn charging(plan: Plan, side: Side, net: Circuit) -> #(Circuit, Dict(Int, Int)) {
  let board = plan.board
  let loads =
    dict.keys(board.nodes)
    |> list.sort(int.compare)
    |> list.filter_map(fn(id) {
      case battery(board, id) && node(board, id).owner == side {
        True -> Ok(Load(id, storage_size(board, id) - reserve(plan, side, id)))
        False -> Error(Nil)
      }
    })
  let #(spare, unpaid) = split_power(net, loads)
  let balances =
    list.fold(unpaid, dict.new(), fn(out, load) {
      dict.insert(out, load.from, storage_size(board, load.from) - load.left)
    })
  #(spare, balances)
}

// Payments at a node use the project's destination, or a negative slot
// for a device and for surplus charge. Stored energy never enters this list.
const device_load = -1

const capacitor_load = -2

fn deliveries(plan: Plan, side: Side) -> power.Deliveries {
  let b = plan.board
  let net = charging_circuit(plan, side)
  let #(after, charges) = charging(plan, side, net)
  let loads =
    list.map2(plan.orders, b.projects, fn(before, p) {
      #(#(p.from, p.to), before.left - p.left)
    })
    |> dict.from_list
  let loads =
    dict.fold(b.feed, loads, fn(out, id, value) {
      dict.insert(out, #(id, device_load), value)
    })
  let loads =
    dict.fold(charges, loads, fn(out, id, value) {
      dict.insert(out, #(id, capacitor_load), value - reserve(plan, side, id))
    })
  let flows =
    list.fold(b.links, dict.new(), fn(out, l) {
      case owner(b, l) == Some(side) {
        True -> {
          let surplus =
            power.capacity(net, l.a, l.b) - power.capacity(after, l.a, l.b)
          dict.insert(out, #(l.a, l.b), local_current(plan, side, l) + surplus)
        }
        False -> out
      }
    })
  power.Deliveries(flows, loads, dict.new())
}

fn apply_walls(plan: Plan, side: Side) -> Plan {
  let b = plan.board
  let guards =
    dict.values(b.nodes)
    |> list.filter(fn(g) {
      g.owner != side
      && span(b, g.id) > 0
      && installed(b, g.id)
      && shield_budget(b, g.id) > 0
    })
    |> list.sort(fn(a, c) {
      case a.at.x == c.at.x {
        True -> int.compare(a.id, c.id)
        False -> int.compare(a.at.x * forward(side), c.at.x * forward(side))
      }
    })
  case guards {
    [] -> plan
    _ -> {
      let initial = Transit(deliveries(plan, side), dict.new(), b.debt)
      let t =
        list.fold(guards, initial, fn(t, g) {
          let edges =
            list.filter_map(b.links, fn(l) {
              let edge = #(l.a, l.b)
              case
                dict.get(t.deliveries.flows, edge),
                wall_hit(b, g, node(b, l.a).at, node(b, l.b).at)
              {
                Ok(flow), Some(_) if flow != 0 -> Ok(edge)
                _, _ -> Error(Nil)
              }
            })
          let budget = shield_budget(b, g.id)
          let #(paid, left) = power.absorb(t.deliveries, edges, budget)
          Transit(
            paid,
            t.balances,
            dict.insert(t.debt, g.id, owed(b, g.id) + budget - left),
          )
        })
      case dict.size(t.deliveries.stopped) {
        0 -> plan
        _ -> settle(plan, side, t)
      }
    }
  }
}

fn settle(plan: Plan, side: Side, t: Transit) -> Plan {
  let paid = fn(id, slot) {
    dict.get(t.deliveries.loads, #(id, slot)) |> result.unwrap(0)
  }
  let projects =
    list.map(plan.orders, fn(p) {
      Project(..p, left: p.left - paid(p.from, p.to))
    })
  let feed =
    dict.map_values(plan.board.feed, fn(id, _) { paid(id, device_load) })
  let board = Board(..plan.board, projects:, feed:)
  let balances =
    dict.fold(board.nodes, t.balances, fn(out, id, n) {
      case n.owner == side && battery(board, id) {
        True ->
          dict.insert(
            out,
            id,
            reserve(plan, side, id) + paid(id, capacitor_load),
          )
        False -> out
      }
    })
  Plan(..plan, board:, transit: Some(Transit(..t, balances:)))
}

// The drag estimate and the real turn apply the same fractional growth.
fn grow_lines(board: Board, pressure: Dict(#(Int, Int), Push)) -> Board {
  let #(tech, links) =
    list.map_fold(board.links, board.tech, fn(tech, l) {
      let pair = key(l.a, l.b)
      case dict.get(pressure, pair) {
        Ok(push) if push.overflow > 0 -> {
          let overflow =
            push.overflow + result.unwrap(dict.get(tech.growth_carry, pair), 0)
          let spent =
            result.unwrap(dict.get(tech.fractions, pair), 0) + overflow / 10
          let #(rating, rest) = widen(line_price(board, l), l.rating, spent)
          let tech =
            Tech(
              ..tech,
              fractions: dict.insert(tech.fractions, pair, rest),
              growth_carry: dict.insert(tech.growth_carry, pair, overflow % 10),
            )
          #(tech, Link(..l, rating:))
        }
        _ -> #(tech, l)
      }
    })
  Board(..board, tech:, links:)
}

fn activate(plan: Plan, side: Side) -> Board {
  let board = plan.board
  let nodes =
    dict.map_values(board.nodes, fn(id, n) {
      case
        upgrading(board, id, id) && n.owner == side,
        core(id),
        project(board, id, id)
      {
        True, True, _ -> Node(..n, invest: n.invest + production(n.invest))
        True, _, Ok(p) -> Node(..n, invest: n.invest + p.total - p.left)
        _, _, _ -> n
      }
    })
  let grown = grow_lines(board, plan.pushes)
  let links =
    list.map(grown.links, fn(l) {
      case project(board, l.a, l.b) {
        Ok(p) if p.left == 0 -> Link(..l, rating: 1)
        _ -> l
      }
    })
  let #(devices, funding) =
    list.fold(board.projects, #(board.devices, board.tech.funding), fn(acc, p) {
      let #(devices, funding) = acc
      case
        p.from == p.to && node(board, p.from).owner == side,
        dict.get(funding, p.from)
      {
        True, Ok(kind) -> {
          let assert Ok(before) =
            list.find(plan.orders, fn(job) {
              job.from == p.from && job.to == p.to
            })
          let s = result.unwrap(dict.get(devices, p.from), empty_skills())
          let next = invest(s, kind, before.left - p.left)
          let funding = case p.left {
            0 -> dict.delete(funding, p.from)
            _ -> funding
          }
          #(dict.insert(devices, p.from, next), funding)
        }
        _, _ -> acc
      }
    })
  Board(
    ..board,
    nodes:,
    links:,
    devices:,
    tech: Tech(..grown.tech, funding:),
    projects: list.filter(real_orders(board, board.projects), fn(p) {
      p.left > 0
    }),
  )
}

// Pick the closest eligible node, with stable IDs breaking ties.
fn closest(board: Board, score: fn(Node) -> Option(Int)) -> Option(Node) {
  let best =
    dict.fold(board.nodes, None, fn(best: Option(#(Int, Node)), _, n) {
      case score(n), best {
        None, _ -> best
        Some(d), Some(#(other, v)) if other < d || other == d && v.id < n.id ->
          best
        Some(d), _ -> Some(#(d, n))
      }
    })
  option.map(best, fn(pair) { pair.1 })
}

/// Manual priority wins over nearest range, including behind the shooter.
pub fn target(board: Board, gun: Node) -> Option(Node) {
  closest(board, fn(v) {
    let d = distance2(gun.at, v.at)
    case
      v.owner != gun.owner
      && d <= reach(board, gun.id) * reach(board, gun.id)
      && !pending(board, v.id),
      dict.get(board.tech.priority, gun.id) == Ok(v.id)
    {
      True, True -> Some(-1)
      True, _ -> Some(d)
      _, _ -> None
    }
  })
}

/// Returns the requested target, or -1 to return to auto targeting.
pub fn mark(model: Model, from: Int, to: Int) -> Option(Int) {
  let b = model.plan.board
  let gun = node(b, from)
  let v = node(b, to)
  case
    online(model, from) && skills(b, from).attack > 0 && gun.owner != v.owner
  {
    True ->
      case dict.get(b.tech.priority, from) == Ok(to) {
        True -> Some(-1)
        False -> Some(to)
      }
    False -> None
  }
}

fn pick(model: Model, from: Int, to: Int) -> Model {
  let board = unspent(model.plan)
  case mark(model, from, to) {
    None -> select(model, Focus(to))
    Some(id) -> {
      let priority = case id {
        -1 -> dict.delete(board.tech.priority, from)
        _ -> dict.insert(board.tech.priority, from, id)
      }
      let b = Board(..board, tech: Tech(..board.tech, priority:))
      case id == -1 || target(b, node(b, from)) == Some(node(b, to)) {
        True -> commit(model, fresh(b, active(model)), Focus(from), "")
        False -> reject(model, "Choose an enemy inside the range circle.")
      }
    }
  }
}

/// Ordered barriers touching this segment. Their generators can be hit directly.
pub fn walls(
  board: Board,
  side: Side,
  a: Point,
  b: Point,
) -> List(#(Node, Point)) {
  dict.values(board.nodes)
  |> list.filter_map(fn(g) {
    case
      g.owner != side && span(board, g.id) > 0 && installed(board, g.id),
      wall_hit(board, g, a, b)
    {
      True, Some(p) -> Ok(#(g, p))
      _, _ -> Error(Nil)
    }
  })
  |> list.sort(fn(x, y) {
    let #(first, _) = x
    let #(second, _) = y
    case first.at.x == second.at.x {
      True -> int.compare(first.id, second.id)
      False ->
        int.compare(
          int.absolute_value(first.at.x - a.x),
          int.absolute_value(second.at.x - a.x),
        )
    }
  })
}

fn clear_device(t: Tech, id: Int) -> Tech {
  Tech(
    ..t,
    priority: dict.delete(t.priority, id),
    funding: dict.delete(t.funding, id),
    headings: dict.delete(t.headings, id),
    work: dict.delete(t.work, id),
    aim: dict.delete(t.aim, id),
    powered: set.delete(t.powered, id),
  )
}

fn remove_node(board: Board, id: Int) -> Board {
  let t = clear_device(board.tech, id)
  let keep = fn(pair: #(Int, Int)) { pair.0 != id && pair.1 != id }
  let tech =
    Tech(
      ..t,
      modes: set.filter(t.modes, keep),
      fractions: dict.filter(t.fractions, fn(pair, _) { keep(pair) }),
      growth_carry: dict.filter(t.growth_carry, fn(pair, _) { keep(pair) }),
      priority: dict.filter(t.priority, fn(_, to) { to != id }),
      aim: dict.filter(t.aim, fn(_, to) { to != id }),
      work: dict.filter(t.work, fn(gun, _) { dict.get(t.aim, gun) != Ok(id) }),
    )
  let nodes =
    list.fold(board.projects, board.nodes, fn(ns, p) {
      case p.from == id && p.junction {
        True -> dict.delete(ns, p.to)
        False -> ns
      }
    })
  Board(
    ..board,
    nodes: dict.delete(nodes, id),
    links: list.filter(board.links, fn(l) { l.a != id && l.b != id }),
    projects: list.filter(board.projects, fn(p) { p.from != id && p.to != id }),
    paused: set.filter(board.paused, fn(pair) { pair.0 != id && pair.1 != id }),
    devices: dict.delete(board.devices, id),
    charge: dict.delete(board.charge, id),
    damage: dict.delete(board.damage, id),
    feed: dict.delete(board.feed, id),
    debt: dict.delete(board.debt, id),
    tech:,
  )
}

fn destroy(model: Model, id: Int) -> Model {
  let b = unspent(model.plan)
  case
    !core(id)
    && node(b, id).owner == active(model)
    && model.panel == ConfirmDestroy
  {
    False -> model
    True -> {
      let b = remove_node(b, id)
      commit(model, fresh(b, active(model)), Idle, "")
    }
  }
}

fn owed(b: Board, id: Int) -> Int {
  result.unwrap(dict.get(b.debt, id), 0)
}

fn shield_budget(b: Board, id: Int) -> Int {
  skills(b, id).barrier
}

fn drain(b: Board, id: Int) -> Board {
  let spent = int.min(shield_budget(b, id), block_cost * interception)
  case spent > 0 {
    False -> b
    True -> Board(..b, debt: dict.insert(b.debt, id, owed(b, id) + spent))
  }
}

fn intercept(b: Board, shooter: Node, victim: Node) -> Board {
  let shield =
    walls(b, shooter.owner, shooter.at, victim.at)
    |> list.find(fn(pair) {
      let #(g, _) = pair
      g.id != victim.id && ready(b, g.id, Shield)
    })
  case shield {
    Ok(#(g, _)) -> drain(b, g.id)
    Error(_) ->
      Board(
        ..drain(b, victim.id),
        damage: dict.insert(
          b.damage,
          victim.id,
          1 + result.unwrap(dict.get(b.damage, victim.id), 0),
        ),
      )
  }
}

@external(javascript, "./grid_live.ffi.mjs", "bearing")
fn bearing(x: Int, y: Int) -> Int

fn fire(b: Board, gun: Node, v: Node) -> Board {
  let t = b.tech
  let id = gun.id
  let power =
    feed(b, id)
    + case dict.get(t.aim, id) == Ok(v.id) {
      True -> result.unwrap(dict.get(t.work, id), 0)
      False -> 0
    }
  let dir = forward(gun.owner)
  let angle = bearing(dir * { v.at.x - gun.at.x }, dir * { v.at.y - gun.at.y })
  let current = result.unwrap(dict.get(t.headings, id), 0)
  let delta = { angle - current + 540 } % 360 - 180
  let limit = power / dot_energy * 45
  let turn = int.clamp(delta, 0 - limit, limit)
  let spent = { int.absolute_value(turn) + 44 } / 45 * dot_energy
  let total = power - spent
  let tech =
    Tech(
      ..t,
      headings: dict.insert(t.headings, id, { current + turn + 360 } % 360),
      work: dict.insert(t.work, id, total % shot_cost),
      aim: dict.insert(t.aim, id, v.id),
    )
  let b = Board(..b, tech:)
  case total >= shot_cost {
    True ->
      list.fold(list.range(1, total / shot_cost), b, fn(b, _) {
        intercept(b, gun, v)
      })
    False -> b
  }
}

fn combat(board: Board, side: Side) -> Board {
  let resolved =
    dict.keys(board.devices)
    |> list.sort(int.compare)
    |> list.fold(board, fn(b, id) {
      let shooter = node(b, id)
      case
        shooter.owner == side && skills(b, id).attack > 0 && installed(b, id),
        target(board, shooter)
      {
        True, Some(v) -> fire(b, shooter, v)
        _, _ -> b
      }
    })
  dict.fold(resolved.damage, resolved, fn(b, id, _) {
    case !core(id) && health(b, id) == 0 {
      True -> remove_node(b, id)
      False -> b
    }
  })
}

/// Operational status for local matches.
pub fn ready(board: Board, id: Int, kind: Device) -> Bool {
  installed(board, id)
  && case kind {
    Shield -> span(board, id) > 0
    Shooter -> feed(board, id) > 0
    Accumulator -> storage(board, id) > 0
  }
}

/// A charged shield needs no extra supply until refilled.
pub fn shielding(m: Model, id: Int) -> Bool {
  let b = m.plan.board
  installed(b, id) && span(b, id) > 0
}

fn finish(model: Model) -> Model {
  let ready = activate(model.plan, active(model))
  let due = case model.plan.transit {
    Some(t) -> t.debt
    None -> ready.debt
  }
  let board =
    Board(
      ..ready,
      charge: dict.merge(ready.charge, next_charge(model)),
      debt: due,
    )
  let next = combat(board, active(model))
  let turn = case won(next) {
    True -> model.turn
    False -> model.turn + 1
  }
  start_turn(next, turn, model.rules_open)
}

/// The tray can also be operated with Enter, arrow keys and Escape.
fn tray(model: Model) -> Model {
  case model.selected {
    Aim(p) -> build(model, preview(model, None, p))
    _ ->
      case list.first(feeders(model)) {
        Error(_) -> reject(model, "No source has power this turn.")
        Ok(n) -> {
          let offset = case active(model) {
            Teal -> 144
            Pink -> -144
          }
          select(
            model,
            Aim(Point(
              int.clamp(n.at.x + offset, margin, width - margin),
              n.at.y,
            )),
          )
        }
      }
  }
}

/// Authorize every action against the starting board and the turn plan.
pub fn update(model: Model, msg: Msg) -> Model {
  case msg, model.confirming || won(model.start), model.selected {
    ToggleMenu, _, _ ->
      Model(
        ..model,
        menu_open: !model.menu_open,
        rules_open: False,
        confirming: False,
        selected: Idle,
        feedback: "",
      )
    ToggleRules, _, _ -> Model(..model, rules_open: !model.rules_open)
    ConfirmRestart(confirming), _, _ -> Model(..model, confirming:)
    Restart, True, _ -> init()
    Restart, _, _ | _, True, _ -> model
    Undo, _, _ ->
      case model.undo {
        [] -> select(model, Idle)
        [plan, ..undo] ->
          Model(..model, plan:, undo:, selected: Idle, feedback: "")
      }
    EndTurn, _, _ -> finish(model)
    TapTray, _, Aim(_) -> select(model, Idle)
    TapTray, _, _ | Tray, _, _ -> tray(model)
    Drag(p), _, _ -> select(model, Aim(p))
    Drop(p), _, _ -> build(model, preview(model, None, p))
    Stretch(a, p), _, _ ->
      case online(model, a) {
        True -> select(model, Pulling(a, limit(p)))
        False -> model
      }
    Release(a, p), _, _ ->
      case online(model, a) {
        True -> build(model, preview(model, Some(a), p))
        False -> model
      }

    Nudge(dx, dy), _, Aim(p) ->
      select(
        model,
        Aim(Point(
          int.clamp(p.x + dx, margin, width - margin),
          int.clamp(p.y + dy, margin, height - margin),
        )),
      )
    Cancel, _, _ -> select(model, Idle)
    Pick(id), _, selection ->
      case dict.has_key(model.plan.board.nodes, id), selection {
        False, _ -> model
        _, Linking(a) -> connect(model, a, id)
        _, Focus(from) if model.panel == Targeting -> pick(model, from, id)
        _, _ -> select(model, Focus(id))
      }
    InspectClash(index), _, _ ->
      case list.first(list.drop(model.plan.supply.crossings, index)) {
        Ok(_) -> select(model, Clash(index))
        Error(_) -> model
      }
    ToggleLine(a, b), _, _ -> toggle_line(model, a, b)
    PickLink(a, b), _, _ ->
      case line(model.plan.board, a, b) {
        Ok(l) -> select(model, Wire(l.a, l.b))
        Error(_) -> model
      }
    BeginLink, _, Focus(id) ->
      case online(model, id) {
        True -> select(model, Linking(id))
        False -> model
      }
    Show(panel), _, Focus(_) -> Model(..model, panel:, feedback: "")
    Destroy, _, Focus(id) -> destroy(model, id)
    StopFunding, _, Focus(id) -> {
      let b = unspent(model.plan)
      case
        dict.has_key(b.tech.funding, id) && node(b, id).owner == active(model)
      {
        False -> model
        True -> {
          let tech = Tech(..b.tech, funding: dict.delete(b.tech.funding, id))
          let board =
            Board(
              ..b,
              tech:,
              projects: list.filter(b.projects, fn(p) {
                p.from != id || p.to != id
              }),
            )
          commit(model, fresh(board, active(model)), Focus(id), "")
        }
      }
    }
    CheckUpgrade(checked), _, Focus(id) -> mode(model, id, checked)

    Install(kind), _, Focus(id) -> install(model, id, kind)
    _, _, _ -> model
  }
}
