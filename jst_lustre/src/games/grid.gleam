//// Grid is a local two-player match. The start-of-turn board supplies the
//// entire turn. The plan records paid construction and current, never reserves.

import games/grid/power.{type Circuit}
import gleam/dict.{type Dict}
import gleam/float
import gleam/int
import gleam/list
import gleam/option.{type Option, None, Some}
import gleam/order
import gleam/set.{type Set}

pub const width = 960

pub const height = 720

pub const reach = 240

/// Length built by one unit of energy for a single lane.
pub const rate = 160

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

/// Work persists as built infrastructure. No unused power survives a turn.
/// The source is always the node that the player pulled from.
pub type Project {
  Project(from: Int, to: Int, total: Int, left: Int, junction: Bool)
}

pub type Board {
  Board(nodes: Dict(Int, Node), links: List(Link), projects: List(Project))
}

pub type Plan {
  Plan(
    board: Board,
    net: Circuit,
    overload: Option(Int),
    upgrades: Set(Int),
    construction: List(#(Int, Int)),
  )
}

pub type Selection {
  Idle
  Focus(Int)
  Linking(Int)
  Wire(Int, Int)
  Aim(Point)
  Pulling(Int, Point)
}

pub type Model {
  Model(
    start: Board,
    turn: Int,
    plan: Plan,
    undo: List(Plan),
    selected: Selection,
    feedback: String,
    rules_open: Bool,
    confirming: Bool,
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
  BeginLink
  Upgrade
  CheckUpgrade(Bool)
  Overload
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

/// Home generators are the two permanent one-unit sources.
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

/// Taking both home generators ends the game.
pub fn won(board: Board) -> Bool {
  node(board, 0).owner == node(board, 1).owner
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

/// Start fresh generation. Crossings without a node are insulated.
pub fn circuit(board: Board, side: Side) -> Circuit {
  network(board, side, set.new())
}

// Enemy devices and offline generators can receive work but never relay it.
fn network(board: Board, side: Side, offline: Set(Int)) -> Circuit {
  let online = fn(id) {
    node(board, id).owner == side && !set.contains(offline, id)
  }
  let net =
    dict.fold(board.nodes, dict.new(), fn(net, id, n) {
      case online(id) && n.level > 0 {
        True -> power.generate(net, id, n.level)
        False -> net
      }
    })
  use net, l <- list.fold(board.links, net)
  case l.rating, online(l.a), online(l.b) {
    0, _, _ -> net
    _, True, own -> power.link(net, l.a, l.b, l.rating, own)
    _, False, True -> power.link(net, l.b, l.a, l.rating, False)
    _, False, False -> net
  }
}

/// Output while the selected generators are shut down.
pub fn output(model: Model, side: Side) -> Int {
  use total, id, n <- dict.fold(model.start.nodes, 0)
  case n.owner == side && !set.contains(model.plan.upgrades, id) {
    True -> total + n.level
    False -> total
  }
}

/// Signed flow along a line as placed. New lines conduct after handoff.
pub fn current(model: Model, l: Link) -> Int {
  case l.rating, online(model, l.a), online(model, l.b) {
    0, _, _ -> 0
    _, True, _ -> l.rating - power.capacity(model.plan.net, l.a, l.b)
    _, False, True -> power.capacity(model.plan.net, l.b, l.a) - l.rating
    _, False, False -> 0
  }
}

/// Clean plan for a new turn. Continue unfinished work oldest first, using
/// only power that can reach the source. Keep the old rating until handoff.
pub fn fresh(board: Board, side: Side) -> Plan {
  let net = circuit(board, side)
  let #(#(net, loads), projects) =
    list.map_fold(board.projects, #(net, []), fn(acc, p) {
      let #(net, loads) = acc
      case node(board, p.from).owner == side && !won(board) {
        False -> #(acc, p)
        True -> {
          let #(net, paid) = power.draw(net, [p.from], p.left)
          let loads = case paid {
            0 -> loads
            _ -> [#(p.from, paid), ..loads]
          }
          #(#(net, loads), Project(..p, left: p.left - paid))
        }
      }
    })
  Plan(Board(..board, projects:), net, None, set.new(), loads)
}

fn start_turn(board: Board, turn: Int, rules: Bool) -> Model {
  let side = case turn % 2 {
    1 -> Teal
    _ -> Pink
  }

  Model(board, turn, fresh(board, side), [], Idle, "", rules, False)
}

/// A single generator and one unit of power for each player.
pub fn init() -> Model {
  let board =
    Board(
      dict.from_list([
        #(0, Node(0, Teal, Point(114, 360), 1)),
        #(1, Node(1, Pink, Point(846, 360), 1)),
      ]),
      [],
      [],
    )
  start_turn(board, 1, False)
}

/// Squared field distance for range, spacing and label clearance.
pub fn distance2(a: Point, b: Point) -> Int {
  let x = a.x - b.x
  let y = a.y - b.y
  x * x + y * y
}

/// All nodes use the same circular range, diagonals included.
pub fn in_range(a: Point, b: Point) -> Bool {
  distance2(a, b) <= reach * reach
}

/// An offline node can receive upgrade power, but cannot supply another site.
pub fn online(model: Model, id: Int) -> Bool {
  case dict.get(model.start.nodes, id) {
    Ok(n) ->
      n.owner == active(model)
      && !pending(model.start, id)
      && !set.contains(model.plan.upgrades, id)
    Error(_) -> False
  }
}

/// Nodes which can deliver at least one unit to a new site this turn.
pub fn feeders(model: Model) -> List(Node) {
  let live = power.reachable(model.plan.net)
  dict.values(model.start.nodes)
  |> list.filter(fn(n) { online(model, n.id) && set.contains(live, n.id) })
}

fn distance(a: Point, b: Point) -> Float {
  let assert Ok(d) = float.square_root(int.to_float(distance2(a, b)))
  d
}

/// Keep the ghost on the ray at maximum reach, then inside the field.
/// Truncating the offset toward the source never rounds past the limit.
pub fn limit(from: Point, p: Point) -> Point {
  let q = case in_range(from, p) {
    True -> p
    False -> {
      let scale = int.to_float(reach) /. distance(from, p)
      Point(
        from.x + float.truncate(int.to_float(p.x - from.x) *. scale),
        from.y + float.truncate(int.to_float(p.y - from.y) *. scale),
      )
    }
  }
  Point(
    int.clamp(q.x, margin, width - margin),
    int.clamp(q.y, margin, height - margin),
  )
}

fn nearest(model: Model, p: Point) -> Result(Int, String) {
  let sources =
    feeders(model)
    |> list.filter(fn(n) { in_range(n.at, p) })
    |> list.sort(fn(a, b) {
      case int.compare(distance2(a.at, p), distance2(b.at, p)) {
        order.Eq -> int.compare(a.id, b.id)
        other -> other
      }
    })
  case sources {
    [n, ..] -> Ok(n.id)
    [] -> Error("Drop inside a powered node’s range.")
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
fn work_length(a: Point, b: Point, rating: Int) -> Float {
  distance(a, b) *. int.to_float(int.max(1, rating))
}

fn price(a: Point, b: Point, rating: Int) -> Int {
  let length = work_length(a, b, rating)
  float.truncate(float.ceiling(length /. int.to_float(rate)))
}

/// Show actual distance completed even when the last unit is a short segment.
pub fn progress(board: Board, l: Link, p: Project) -> Int {
  let length = work_length(node(board, l.a).at, node(board, l.b).at, l.rating)
  let done = int.to_float({ p.total - p.left } * rate)
  int.min(100, float.truncate(100.0 *. done /. length))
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
    None -> #(dict.size(board.nodes), p, True)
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
    _ ->
      case online(model, a), in_range(source.at, at), project(board, a, b) {
        False, _, _ -> Error("Pull from one of your online nodes.")
        _, False, _ -> Error("Outside maximum range.")
        _, _, Ok(_) -> Error("Work is already underway on this line.")
        True, True, _ -> {
          let overlaps =
            junction
            && list.any(dict.values(board.nodes), fn(n) {
              distance2(n.at, at) < spacing * spacing
            })
          case
            overlaps,
            pending(board, b),
            set.contains(model.plan.upgrades, b),
            power.available(model.plan.net, a)
          {
            True, _, _, _ -> Error("Leave more space between nodes.")
            _, True, _, _ ->
              Error("Finish the first conduit before connecting here.")
            _, _, True, _ -> Error("This node is offline for an upgrade.")
            _, _, _, 0 -> Error("No energy can reach the source this turn.")
            _, _, _, _ ->
              Ok(Proposal(
                a,
                b,
                at,
                junction,
                int.max(1, rating * 2),
                price(source.at, at, rating),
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
      let at = limit(node(model.start, a).at, p)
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

fn build(model: Model, order: Result(Proposal, String)) -> Model {
  case order {
    Error(reason) -> reject(select(model, Idle), reason)
    Ok(q) -> {
      let board = model.plan.board
      let #(net, paid) = power.draw(model.plan.net, [q.from], q.cost)
      let work = Project(q.from, q.to, q.cost, q.cost - paid, q.junction)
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
      let next = Board(nodes, links, list.append(board.projects, [work]))
      let plan =
        Plan(..model.plan, board: next, net:, construction: [
          #(q.from, paid),
          ..model.plan.construction
        ])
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

/// A checkbox change must leave every earlier build funded. Re-solve the
/// whole turn with the proposed generators off, including their relay paths.
fn refit(model: Model, upgrades: Set(Int)) -> Result(Circuit, Nil) {
  let net = network(model.start, active(model), upgrades)
  let costs =
    set.to_list(upgrades)
    |> list.map(fn(id) { #(id, node(model.start, id).level + 1) })
  let busy =
    list.any(model.plan.construction, fn(load) {
      set.contains(upgrades, load.0)
    })
  case busy {
    True -> Error(Nil)
    False -> {
      use result, load <- list.fold(
        list.append(model.plan.construction, costs),
        Ok(net),
      )
      case result {
        Error(_) -> Error(Nil)
        Ok(net) -> {
          let #(id, cost) = load
          let #(net, paid) = power.draw(net, [id], cost)
          case paid == cost {
            True -> Ok(net)
            False -> Error(Nil)
          }
        }
      }
    }
  }
}

/// A core never changes its output. New levels require outside power.
pub fn can_upgrade(model: Model, id: Int) -> Bool {
  case
    online(model, id) && !core(id) && node(model.start, id).level < max_level
  {
    False -> False
    True ->
      case refit(model, set.insert(model.plan.upgrades, id)) {
        Ok(_) -> True
        Error(_) -> False
      }
  }
}

fn check_upgrade(model: Model, id: Int, checked: Bool) -> Model {
  let current = model.plan.upgrades
  case
    checked == set.contains(current, id)
    || core(id)
    || pending(model.plan.board, id)
    || node(model.plan.board, id).owner != active(model)
    || node(model.plan.board, id).level >= max_level
  {
    True -> model
    False -> {
      let upgrades = case checked {
        True -> set.insert(current, id)
        False -> set.delete(current, id)
      }
      case refit(model, upgrades) {
        Error(_) ->
          reject(model, "The rest of the network must supply this upgrade.")
        Ok(net) ->
          commit(model, Plan(..model.plan, net:, upgrades:), Focus(id), "")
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

/// The defender can direct its whole fresh network into the target.
/// Overload requires one more unit and consumes exactly that much.
pub fn defense(model: Model, id: Int) -> Int {
  let target = node(model.start, id)
  power.available(circuit(model.start, target.owner), id)
}

fn overload(model: Model, id: Int) -> Model {
  case
    node(model.start, id).owner == active(model) || pending(model.start, id)
  {
    True -> model
    False -> {
      let cost = defense(model, id) + 1
      let #(net, paid) = power.draw(model.plan.net, [id], cost)
      case paid == cost {
        False ->
          reject(
            model,
            "Insufficient flow. Add or upgrade conduits to this target.",
          )
        True ->
          commit(
            model,
            Plan(..model.plan, net:, overload: Some(id)),
            Focus(id),
            "Overload funded. End turn to capture.",
          )
      }
    }
  }
}

fn activate(plan: Plan) -> Board {
  let board = plan.board
  let nodes =
    set.fold(plan.upgrades, board.nodes, fn(ns, id) {
      let n = node(board, id)
      dict.insert(ns, id, Node(..n, level: n.level + 1))
    })
  let links =
    list.map(board.links, fn(l) {
      case project(board, l.a, l.b) {
        Ok(p) if p.left == 0 -> Link(..l, rating: int.max(1, l.rating * 2))
        _ -> l
      }
    })
  Board(nodes, links, list.filter(board.projects, fn(p) { p.left > 0 }))
}

fn finish(model: Model) -> Model {
  let board = activate(model.plan)

  let next = case model.plan.overload {
    None -> board
    Some(id) -> {
      let side = active(model)
      let level = case core(id) {
        True -> 1
        False -> 0
      }
      let captured = Node(..node(board, id), owner: side, level:)
      let links =
        list.filter(board.links, fn(l) {
          case l.a == id, l.b == id {
            True, _ -> node(board, l.b).owner == side
            _, True -> node(board, l.a).owner == side
            _, _ -> True
          }
        })
      let projects =
        list.filter(board.projects, fn(p) { p.from != id && p.to != id })
      // A captured endpoint must not leave a zero-capacity line behind.
      let links =
        list.filter(links, fn(l) { l.rating > 0 || { l.a != id && l.b != id } })
      Board(dict.insert(board.nodes, id, captured), links, projects)
    }
  }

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
        Error(_) ->
          reject(model, "No energy left. End your turn or undo a build.")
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

/// Authorize every action against the starting board and remaining power.
pub fn update(model: Model, msg: Msg) -> Model {
  case msg, model.confirming || won(model.start), model.selected {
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
    _, _, _ if model.plan.overload != None -> model
    TapTray, _, Aim(_) -> select(model, Idle)
    TapTray, _, _ | Tray, _, _ -> tray(model)
    Drag(p), _, _ -> select(model, Aim(p))
    Drop(p), _, _ -> build(model, preview(model, None, p))
    Stretch(a, p), _, _ ->
      case online(model, a) {
        True -> select(model, Pulling(a, limit(node(model.start, a).at, p)))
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

    Overload, _, Focus(id) ->
      case dict.has_key(model.start.nodes, id) {
        True -> overload(model, id)
        False -> model
      }
    _, _, _ -> model
  }
}
