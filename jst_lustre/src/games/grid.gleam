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

/// Two energy per completed junction, measured in hundredths.
pub const storage_limit = 200

/// Energy produced by each level of the core.
pub const per_level = 4

/// Output in hundredths. Junctions always have level zero.
pub fn production(level: Int) -> Int {
  level * per_level * unit
}

pub const spacing = 108

pub const margin = 52

pub const max_level = 5

pub type Side {
  Teal
  Pink
}

/// Continuous field coordinates rounded to one logical pixel.
pub type Point {
  Point(x: Int, y: Int)
}

pub type Node {
  Node(id: Int, owner: Side, at: Point, level: Int)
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

/// Both installations share the junction's two-unit capacitor.
pub type Device {
  Shooter
  Shield
}

/// Cost to install at a completed junction, in hundredths of an energy unit.
pub fn device_cost(device: Device) -> Int {
  case device {
    Shooter -> 300
    Shield -> 200
  }
}

/// Width and length are world coordinates. The camera rotates both axes.
pub const shooter_range = 200

pub const half_lane = 48

pub const wall_span = 100

pub const interception = 3

/// Distance towards the opponent is positive in either seat.
pub fn forward(side: Side) -> Int {
  case side {
    Teal -> 1
    Pink -> -1
  }
}

/// One endpoint on a wall counts on its front half only. Compare the
/// exact intersection before rounding the height for the display.
pub fn wall_hit(g: Node, a: Point, b: Point) -> Option(Point) {
  let sign = forward(g.owner)
  let dx = b.x - a.x
  let h = { a.y - g.at.y } * dx + { g.at.x - a.x } * { b.y - a.y }
  case
    { { a.x - g.at.x } * sign > 0 } != { { b.x - g.at.x } * sign > 0 }
    && int.absolute_value(h) <= wall_span * int.absolute_value(dx)
  {
    True -> Some(Point(g.at.x, g.at.y + h / dx))
    False -> None
  }
}

pub const core_hp = 60

pub const shot_cost = 100

pub const block_cost = 125

pub const junction_hp = 5

/// Remaining hits before losing a core or a junction.
pub fn health(board: Board, id: Int) -> Int {
  let total = case core(id) {
    True -> core_hp
    False -> junction_hp
  }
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
    devices: Dict(Int, Device),
    damage: Dict(Int, Int),
    // Delivered device energy per 5s cycle (or turn), in hundredths.
    feed: Dict(Int, Int),
    credit: Dict(Int, Int),
  )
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

pub type Plan {
  Plan(
    board: Board,
    net: Circuit,
    supply: Supply,
    // Work before this turn's allocation. A second pull shares the same supply.
    orders: List(Project),
    transit: Option(Transit),
  )
}

/// Local turn result after hostile walls, kept provisional for undo.
pub type Transit {
  Transit(
    deliveries: power.Deliveries,
    balances: Dict(Int, Int),
    credit: Dict(Int, Int),
  )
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
    locked: Bool,
  )
}

pub type Model {
  Model(
    start: Board,
    turn: Int,
    plan: Plan,
    undo: List(Plan),
    selected: Selection,
    menu_open: Bool,
    feedback: String,
    rules_open: Bool,
    confirming: Bool,
    live: Option(Telemetry),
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
  Upgrade
  CheckUpgrade(Bool)
  Install(Device)
  Undo
  EndTurn
  ToggleRules
  ConfirmRestart(Bool)
  Restart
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

/// Look up an endpoint on a board. IDs are stable even after capture.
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
    _, Ok(n) -> { l.rating - n } * unit
    _, _ -> l.rating * unit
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
  case project(board, l.a, l.a), project(board, l.b, l.b) {
    Ok(_), Ok(_) -> net
    Ok(_), _ -> power.link(net, l.b, l.a, cap, False)
    _, Ok(_) -> power.link(net, l.a, l.b, cap, False)
    _, _ -> power.link(net, l.a, l.b, cap, True)
  }
}

fn network(board: Board, side: Side) -> Circuit {
  let own = fn(id) { node(board, id).owner == side }
  let net =
    dict.fold(board.nodes, dict.new(), fn(net, id, n) {
      case core(id) && own(id) {
        True -> {
          let output = production(n.level)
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
  let rating = l.rating * unit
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

/// A core is offline from the upgrade order until its owner's next turn.
pub fn offline(model: Model, side: Side) -> Bool {
  set.contains(model.plan.board.offline, side)
}

/// The core's actual production before crossing losses.
pub fn output(model: Model, side: Side) -> Int {
  let board = model.plan.board
  use total, id, n <- dict.fold(board.nodes, 0)
  case core(id) && n.owner == side && !offline(model, side) {
    True -> total + production(n.level)
    False -> total
  }
}

// Resolve crossings and upgrade prerequisites from core output alone.
fn budget(board: Board, side: Side, supply: Supply) -> Circuit {
  let charge =
    dict.filter(board.charge, fn(id, amount) {
      amount > 0 && node(board, id).owner == side && !installed(board, id)
    })
  power.with_charge(team(supply, side), charge)
}

fn installed(board: Board, id: Int) -> Bool {
  dict.has_key(board.devices, id) && project(board, id, id) == Error(Nil)
}

fn storage(board: Board, id: Int) -> Int {
  dict.get(board.charge, id) |> result.unwrap(0)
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
  case node(board, id).owner == side && !installed(board, id) {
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
    None, Some(t) -> {
      let start =
        storage(board, id)
        * interception
        + result.unwrap(dict.get(board.credit, id), 0)
      let finish =
        result.unwrap(dict.get(t.balances, id), storage(board, id))
        * interception
        + result.unwrap(dict.get(t.credit, id), 0)
      int.max(0, start - finish)
    }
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
// capacitors wait for surplus. An installed device reserves its own charge.
fn share(
  board: Board,
  side: Side,
  net: Circuit,
  jobs: List(Project),
) -> #(Circuit, List(Project), Dict(Int, Int)) {
  let online = !set.contains(board.offline, side)
  let builds =
    list.map(jobs, fn(p) {
      Load(p.from, case online && node(board, p.from).owner == side {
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
        n.owner == side && installed(board, id),
        dict.get(board.devices, id)
      {
        True, Ok(Shield) -> Ok(Load(id, storage_limit - storage(board, id)))
        True, Ok(Shooter) ->
          case target(board, n) {
            Some(_) -> Ok(Load(id, power.remaining(net)))
            None -> Error(Nil)
          }
        _, _ -> Error(Nil)
      }
    })
  let #(net, unpaid) = split_power(net, list.append(builds, devices))
  let #(work, rest) = list.split(unpaid, list.length(jobs))
  let updated =
    list.map2(jobs, work, fn(p, load) {
      case online && node(board, p.from).owner == side {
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
    [last] if no_devices -> {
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
      case list.last(after), after == jobs {
        Ok(p), False if p.left > 0 ->
          estimate(
            board,
            side,
            power.with_charge(net, power.charges(spent)),
            list.filter(after, fn(job) { job.left > 0 }),
            turn + 1,
          )
        _, True -> 0
        _, _ -> turn
      }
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
  let #(net, projects, feed) = case won(board) {
    True -> #(net, board.projects, dict.new())
    False -> share(board, side, net, board.projects)
  }
  let plan =
    Plan(Board(..board, projects:, feed:), net, supply, board.projects, None)
  apply_walls(plan, side)
}

fn start_turn(board: Board, turn: Int, rules: Bool) -> Model {
  let side = case turn % 2 {
    1 -> Teal
    _ -> Pink
  }

  let board = case set.contains(board.offline, side) && !won(board) {
    True -> {
      let nodes =
        dict.map_values(board.nodes, fn(id, n) {
          case core(id) && n.owner == side {
            True -> Node(..n, level: n.level + 1)
            False -> n
          }
        })
      Board(..board, nodes:, offline: set.delete(board.offline, side))
    }
    False -> board
  }
  Model(
    board,
    turn,
    fresh(board, side),
    [],
    Idle,
    False,
    "",
    rules,
    False,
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
    Plan(board, budget(board, side, supply), supply, board.projects, None)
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
  Model(..model, start: board, turn:, plan:, selected:, live: Some(telemetry))
}

/// Each player starts with a single core producing four energy per turn.
pub fn init() -> Model {
  let board =
    Board(
      dict.from_list([
        #(0, Node(0, Teal, Point(114, 360), 1)),
        #(1, Node(1, Pink, Point(846, 360), 1)),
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
  case dict.get(model.start.nodes, id) {
    Ok(n) ->
      n.owner == active(model)
      && !pending(model.start, id)
      && !offline(model, active(model))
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
  let nodes = dict.values(model.start.nodes)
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
/// source, labour cost and target rating.
pub type Proposal {
  Proposal(
    from: Int,
    to: Int,
    at: Point,
    junction: Bool,
    rating: Int,
    cost: Int,
  )
}

// A redraw lays as many extra lanes as the existing line already has.
fn price(a: Point, b: Point, rating: Int, junction: Bool) -> Int {
  let line =
    distance(a, b)
    *. int.to_float(int.max(1, rating))
    /. int.to_float(dot_energy)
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
  // Capturing a construction source can leave a gap in node IDs.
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
  let rating = case line(board, a, b) {
    Ok(l) -> l.rating
    Error(_) -> 0
  }
  case a == b {
    True -> Error("Pull away from the node.")
    _
      if at.x < margin
      || at.x > width - margin
      || at.y < margin
      || at.y > height - margin
    -> Error("Drop inside the field, away from the edge.")
    _ if rating >= 32 -> Error("Maximum conduit capacity reached.")
    _ ->
      case online(model, a), project(board, a, b) {
        False, _ -> Error("Pull from one of your online nodes.")
        _, Ok(_) -> Error("Work is already underway on this line.")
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
              Ok(Proposal(
                a,
                b,
                at,
                junction,
                int.max(1, rating * 2),
                price(source.at, at, rating, junction),
              ))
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
  Model(..model, selected:, feedback: "")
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
      let l = case line(board, q.from, q.to) {
        Ok(l) -> l
        Error(_) -> Link(q.from, q.to, 0)
      }
      let links = case l.rating {
        0 -> [l, ..board.links]
        _ -> board.links
      }
      let next =
        Board(
          ..board,
          nodes:,
          links:,
          projects: list.append(model.plan.orders, [work]),
        )
      // Retracing removes both directions immediately. Fund a reverse
      // pull from the other bank if that is where the supply remains.
      let supply = resolve(next)
      let side = active(model)
      let net = budget(next, side, supply)
      let next = case
        l.rating > 0
        && power.available(net, work.to) > power.available(net, work.from)
      {
        True -> {
          let reversed = Project(..work, from: work.to, to: work.from)
          Board(..next, projects: list.append(model.plan.orders, [reversed]))
        }
        False -> next
      }
      let plan = allocate(next, side, supply)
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

/// Switch lines before placing a new build.
pub fn before_orders(model: Model) -> Bool {
  !offline(model, active(model))
  && list.length(model.plan.orders) == list.length(model.start.projects)
}

/// Going from level L to L+1 needs L connected junctions and a whole turn.
pub fn can_upgrade(model: Model, id: Int) -> Bool {
  let n = node(model.plan.board, id)
  core(id)
  && online(model, id)
  && before_orders(model)
  && n.level < max_level
  && connected(model) >= n.level
}

fn check_upgrade(model: Model, id: Int, checked: Bool) -> Model {
  let side = active(model)
  let board = model.plan.board
  case
    !core(id)
    || node(board, id).owner != side
    || checked == offline(model, side)
  {
    True -> model
    False ->
      case checked && !can_upgrade(model, id) {
        True ->
          reject(
            model,
            "Upgrade before building, with enough connected junctions.",
          )
        False -> {
          let offline = case checked {
            True -> set.insert(board.offline, side)
            False -> set.delete(board.offline, side)
          }
          // Rewind even automatic work. The blackout lasts through the
          // opponent's turn and costs the entire normal production cycle.
          let board = Board(..model.start, paused: board.paused, offline:)
          commit(model, fresh(board, side), Focus(id), "")
        }
      }
  }
}

/// Keyboard equivalent of retracing the selected line.
pub fn redraw(model: Model, a: Int, b: Int) -> Result(Proposal, String) {
  let board = model.plan.board
  case proposal(model, a, node(board, b).at, Some(b)) {
    Ok(q) -> Ok(q)
    Error(_) -> proposal(model, b, node(board, a).at, Some(a))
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
  case line(model.start, a, b) {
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
          let board = Board(..model.start, paused:)
          let plan = fresh(board, active(model))
          commit(model, plan, model.selected, "")
        }
      }
  }
}

fn install(model: Model, id: Int, device: Device) -> Model {
  let b = model.plan.board
  case
    core(id)
    || !online(model, id)
    || dict.has_key(b.devices, id)
    || build_power(model, id) == 0
  {
    True -> reject(model, "Choose a powered junction with no device.")
    False -> {
      let cost = device_cost(device)
      // A project on the node itself shares power with all conduit jobs.
      let work = Project(id, id, cost, cost, False)
      let board =
        Board(
          ..b,
          devices: dict.insert(b.devices, id, device),
          projects: list.append(model.plan.orders, [work]),
        )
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

/// Energy delivered to one device per turn or five-second power cycle.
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

fn shield_feed(board: Board, id: Int) -> Int {
  case dict.get(board.devices, id) {
    Ok(Shield) -> feed(board, id)
    _ -> 0
  }
}

fn charging(plan: Plan, side: Side, net: Circuit) -> #(Circuit, Dict(Int, Int)) {
  let board = plan.board
  let loads =
    dict.keys(board.nodes)
    |> list.sort(int.compare)
    |> list.filter_map(fn(id) {
      case !core(id) && node(board, id).owner == side && !pending(board, id) {
        True ->
          Ok(Load(
            id,
            storage_limit - reserve(plan, side, id) - shield_feed(board, id),
          ))
        False -> Error(Nil)
      }
    })
  let #(spare, unpaid) = split_power(net, loads)
  let balances =
    list.fold(unpaid, dict.new(), fn(out, load) {
      dict.insert(out, load.from, storage_limit - load.left)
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
      dict.insert(
        out,
        #(id, capacitor_load),
        value - reserve(plan, side, id) - shield_feed(b, id),
      )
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
      && dict.get(b.devices, g.id) == Ok(Shield)
      && installed(b, g.id)
      && {
        storage(b, g.id) > 0 || result.unwrap(dict.get(b.credit, g.id), 0) > 0
      }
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
      let initial = Transit(deliveries(plan, side), dict.new(), b.credit)
      let t =
        list.fold(guards, initial, fn(t, g) {
          let edges =
            list.filter_map(b.links, fn(l) {
              let edge = #(l.a, l.b)
              case
                dict.get(t.deliveries.flows, edge),
                wall_hit(g, node(b, l.a).at, node(b, l.b).at)
              {
                Ok(flow), Some(_) if flow != 0 -> Ok(edge)
                _, _ -> Error(Nil)
              }
            })
          let budget =
            storage(b, g.id)
            * interception
            + result.unwrap(dict.get(b.credit, g.id), 0)
          let #(paid, left) = power.absorb(t.deliveries, edges, budget)
          Transit(
            paid,
            dict.insert(t.balances, g.id, left / interception),
            dict.insert(t.credit, g.id, left % interception),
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
      case n.owner == side && !core(id) && !pending(board, id) {
        True ->
          dict.insert(
            out,
            id,
            reserve(plan, side, id)
              + shield_feed(board, id)
              + paid(id, capacitor_load),
          )
        False -> out
      }
    })
  Plan(..plan, board:, transit: Some(Transit(..t, balances:)))
}

fn activate(plan: Plan) -> Board {
  let board = plan.board
  let links =
    list.map(board.links, fn(l) {
      case project(board, l.a, l.b) {
        Ok(p) if p.left == 0 -> Link(..l, rating: int.max(1, l.rating * 2))
        _ -> l
      }
    })
  Board(
    ..board,
    links:,
    projects: list.filter(board.projects, fn(p) { p.left > 0 }),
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

/// Shooters face the opposite edge and fire down a rectangular lane.
pub fn target(board: Board, gun: Node) -> Option(Node) {
  closest(board, fn(v) {
    let dx = forward(gun.owner) * { v.at.x - gun.at.x }
    case
      v.owner != gun.owner
      && dx > 0
      && dx <= shooter_range
      && int.absolute_value(v.at.y - gun.at.y) <= half_lane
      && !pending(board, v.id)
    {
      True -> Some(distance2(gun.at, v.at))
      False -> None
    }
  })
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
      g.owner != side
      && dict.get(board.devices, g.id) == Ok(Shield)
      && installed(board, g.id),
      wall_hit(g, a, b)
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

fn capture(board: Board, id: Int, side: Side) -> Board {
  let reset = Node(..node(board, id), owner: side)
  let nodes =
    list.fold(board.projects, board.nodes, fn(ns, p) {
      case p.from == id && p.junction {
        True -> dict.delete(ns, p.to)
        False -> ns
      }
    })
  Board(
    ..board,
    nodes: dict.insert(nodes, id, reset),
    links: list.filter(board.links, fn(l) { l.a != id && l.b != id }),
    projects: list.filter(board.projects, fn(p) { p.from != id && p.to != id }),
    paused: set.filter(board.paused, fn(pair) { pair.0 != id && pair.1 != id }),
    devices: dict.delete(board.devices, id),
    charge: dict.delete(board.charge, id),
    damage: dict.delete(board.damage, id),
    feed: dict.delete(board.feed, id),
    credit: dict.delete(board.credit, id),
  )
}

fn intercept(b: Board, shooter: Node, victim: Node) -> Board {
  let shield =
    walls(b, shooter.owner, shooter.at, victim.at)
    |> list.find(fn(pair) {
      let #(g, _) = pair
      g.id != victim.id && ready(b, g.id, Shield)
    })
  case shield {
    Ok(#(g, _)) ->
      Board(
        ..b,
        charge: dict.insert(b.charge, g.id, storage(b, g.id) - block_cost),
      )
    Error(_) ->
      Board(
        ..b,
        damage: dict.insert(
          b.damage,
          victim.id,
          1 + result.unwrap(dict.get(b.damage, victim.id), 0),
        ),
      )
  }
}

fn combat(board: Board, side: Side) -> Board {
  let resolved =
    dict.keys(board.devices)
    |> list.sort(int.compare)
    |> list.fold(board, fn(b, id) {
      let shooter = node(b, id)
      let total = storage(b, id) + feed(board, id)
      case
        shooter.owner == side
        && dict.get(b.devices, id) == Ok(Shooter)
        && installed(b, id)
        && total >= shot_cost,
        target(board, shooter)
      {
        True, Some(v) -> {
          let b =
            Board(..b, charge: dict.insert(b.charge, id, total % shot_cost))
          list.fold(list.range(1, total / shot_cost), b, fn(b, _) {
            intercept(b, shooter, v)
          })
        }
        _, _ -> b
      }
    })
  dict.fold(resolved.damage, resolved, fn(b, id, _) {
    case !core(id) && health(b, id) == 0 {
      True -> capture(b, id, side)
      False -> b
    }
  })
}

/// Devices operate on their own stored charge during a core upgrade.
pub fn ready(board: Board, id: Int, kind: Device) -> Bool {
  let cost = case kind {
    Shooter -> shot_cost
    Shield -> block_cost
  }
  dict.get(board.devices, id) == Ok(kind)
  && installed(board, id)
  && storage(board, id) >= cost
}

fn finish(model: Model) -> Model {
  let ready = activate(model.plan)
  let credit = case model.plan.transit {
    Some(t) -> t.credit
    None -> ready.credit
  }
  let board =
    Board(
      ..ready,
      charge: dict.merge(ready.charge, next_charge(model)),
      credit:,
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
        _, Focus(same) if id == same -> select(model, Idle)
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
    CheckUpgrade(checked), _, Focus(id) -> check_upgrade(model, id, checked)
    Upgrade, _, Wire(a, b) -> build(model, redraw(model, a, b))

    Install(kind), _, Focus(id) -> install(model, id, kind)
    _, _, _ -> model
  }
}
