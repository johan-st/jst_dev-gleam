//// Grid is a local, two-player experiment. A move stays reversible until
//// End turn. All transfers use the same snapshot, including at a junction.

import gleam/dict.{type Dict}
import gleam/int
import gleam/list
import gleam/option.{type Option, None, Some}
import gleam/set.{type Set}

pub const width = 9

pub const height = 7

pub const production = 4

pub type Side {
  Teal
  Pink
}

/// Zero-based board coordinates, with the origin at the top left.
pub type Point {
  Point(x: Int, y: Int)
}

/// Outgoing conduits are directed. A node with no outlets stores its supply.
pub type Node {
  Node(owner: Side, supply: Int, outlets: List(Point))
}

pub type Board =
  Dict(Point, Node)

/// Placement can start at either the new site or its feeder.
pub type Plan {
  Idle
  Site(Point)
  Source(Point)
  Connect(from: Point, to: Point)
}

/// The same numbers drive the preview, combat and last turn's report.
pub type Delivery {
  Delivery(from: Point, to: Point, amount: Int, defense: Option(Int))
}

pub type Model {
  Model(
    board: Board,
    turn: Int,
    plan: Plan,
    last: Option(Delivery),
    rules_open: Bool,
    confirming: Bool,
  )
}

pub type Msg {
  Pick(Point)
  Undo
  EndTurn
  ToggleRules
  ConfirmRestart(Bool)
  Restart
}

/// Start with two live branches per side, ready to extend or combine.
pub fn init() -> Model {
  let board =
    [Teal, Pink]
    |> list.flat_map(fn(side) {
      let x = fn(offset) {
        case side {
          Teal -> offset
          Pink -> width - 1 - offset
        }
      }
      let branches =
        [2, 4]
        |> list.flat_map(fn(y) {
          [
            #(Point(x(1), y), Node(side, 2, [Point(x(2), y)])),
            #(Point(x(2), y), Node(side, 2, [])),
          ]
        })
      [
        #(core(side), Node(side, production, [Point(x(1), 2), Point(x(1), 4)])),
        ..branches
      ]
    })
    |> dict.from_list
  Model(board, 1, Idle, None, False, False)
}

/// The home positions stay fixed even when a core falls.
pub fn core(side: Side) -> Point {
  case side {
    Teal -> Point(0, height / 2)
    Pink -> Point(width - 1, height / 2)
  }
}

/// Teal starts. A winning move leaves the winner on turn.
pub fn active(model: Model) -> Side {
  case model.turn % 2 {
    1 -> Teal
    _ -> Pink
  }
}

/// Controlling both cores ends play.
pub fn won(board: Board) -> Bool {
  let assert Ok(left) = dict.get(board, core(Teal))
  let assert Ok(right) = dict.get(board, core(Pink))
  left.owner == right.owner
}

fn trace(board: Board, seen: Set(Point), point: Point) -> Set(Point) {
  case set.contains(seen, point), dict.get(board, point) {
    False, Ok(node) -> {
      use reached, next <- list.fold(node.outlets, set.insert(seen, point))
      trace(board, reached, next)
    }
    _, _ -> seen
  }
}

/// Cut-off nodes keep their reserves but cannot send until reconnected.
pub fn powered(board: Board, side: Side) -> Set(Point) {
  trace(board, set.new(), core(side))
}

fn adjacent(a: Point, b: Point) -> Bool {
  a != b
  && int.absolute_value(a.x - b.x) <= 1
  && int.absolute_value(a.y - b.y) <= 1
}

/// Amount sent down one outlet. Integer remainders stay at the fork.
pub fn share(node: Node) -> Int {
  case node.outlets {
    [] -> 0
    links -> node.supply / list.length(links)
  }
}

fn connect(board: Board, from: Point, to: Point) -> Option(Plan) {
  let assert Ok(source) = dict.get(board, from)
  case adjacent(from, to), list.contains(source.outlets, to) {
    True, False ->
      case dict.get(board, to) {
        Ok(target) if target.owner == source.owner -> {
          // A new route can merge with another branch, never feed itself.
          case set.contains(trace(board, set.new(), to), from) {
            True -> None
            False -> Some(Connect(from, to))
          }
        }
        Ok(_) ->
          case source.supply > list.length(source.outlets) {
            True -> Some(Connect(from, to))
            False -> None
          }
        Error(_) -> Some(Connect(from, to))
      }
    _, _ -> None
  }
}

/// The board and the update function share the same legal choices.
/// Collect the live sources once, then check each site against them.
pub fn choices(model: Model) -> fn(Point) -> Option(Plan) {
  let live = powered(model.board, active(model))
  let sources = set.to_list(live)
  let locked = model.confirming || won(model.board)
  fn(point) {
    case model.plan, set.contains(live, point) {
      _, _
        if locked
        || point.x < 0
        || point.x >= width
        || point.y < 0
        || point.y >= height
      -> None
      Idle, True -> Some(Source(point))
      Idle, False -> {
        let open = !dict.has_key(model.board, point)
        case open && list.any(sources, adjacent(point, _)) {
          True -> Some(Site(point))
          False -> None
        }
      }
      Source(p), _ | Site(p), _ if p == point -> Some(Idle)
      Source(from), _ -> connect(model.board, from, point)
      Site(to), True -> connect(model.board, point, to)
      _, _ -> None
    }
  }
}

fn adjust(board: Board, point: Point, delta: Int) -> Board {
  let assert Ok(node) = dict.get(board, point)
  dict.insert(board, point, Node(..node, supply: node.supply + delta))
}

/// Show a planned node and conduit without spending any supply.
pub fn preview(model: Model) -> Board {
  let board = model.board
  case model.plan {
    Idle | Source(_) -> board
    Site(p) -> dict.insert(board, p, Node(active(model), 0, []))
    Connect(from, to) -> {
      let assert Ok(node) = dict.get(board, from)
      let board = case dict.has_key(board, to) {
        True -> board
        False -> dict.insert(board, to, Node(node.owner, 0, []))
      }
      dict.insert(board, from, Node(..node, outlets: [to, ..node.outlets]))
    }
  }
}

/// Only a new conduit can lead into hostile territory.
pub fn delivery(model: Model) -> Option(Delivery) {
  case model.plan {
    Connect(from, to) -> {
      let board = preview(model)
      let assert Ok(source) = dict.get(board, from)
      let assert Ok(target) = dict.get(board, to)
      let defense = case source.owner == target.owner {
        True -> None
        False -> Some(target.supply)
      }
      Some(Delivery(from, to, share(source), defense))
    }
    _ -> None
  }
}

fn resolve(board: Board, side: Side, move: Option(Delivery)) -> Board {
  case move {
    Some(Delivery(_, to, amount, Some(defense))) -> {
      // Supply cancels one for one. The loser of the clash loses its
      // incoming lines. A captured node also drops its old outlets.
      let board = case amount > defense {
        True -> dict.insert(board, to, Node(side, amount - defense, []))
        False -> {
          let assert Ok(target) = dict.get(board, to)
          dict.insert(board, to, Node(..target, supply: defense - amount))
        }
      }
      let assert Ok(held) = dict.get(board, to)
      dict.map_values(board, fn(_, node) {
        case node.owner == held.owner {
          True -> node
          False ->
            Node(..node, outlets: list.filter(node.outlets, fn(p) { p != to }))
        }
      })
    }
    _ -> board
  }
}

fn advance(model: Model) -> Model {
  let side = active(model)
  let start = preview(model)
  let move = delivery(model)
  // Read only from start. A junction cannot forward what it just received.
  let board =
    powered(model.board, side)
    |> set.fold(start, fn(board, point) {
      let assert Ok(node) = dict.get(start, point)
      let amount = share(node)
      use board, target <- list.fold(node.outlets, board)
      board
      |> adjust(point, -amount)
      |> adjust(target, amount)
    })
    |> adjust(core(side), production)
    |> resolve(side, move)
  let turn = case won(board) {
    True -> model.turn
    False -> model.turn + 1
  }
  Model(..model, board:, turn:, plan: Idle, last: move)
}

/// End turn without a build to stockpile. A partial move must be completed
/// or undone first, so an accidental click cannot strand a new node.
pub fn update(model: Model, msg: Msg) -> Model {
  case msg, model.confirming || won(model.board) {
    ToggleRules, _ -> Model(..model, rules_open: !model.rules_open)
    ConfirmRestart(confirming), _ -> Model(..model, confirming:)
    Restart, True -> init()
    Restart, _ | _, True -> model
    Undo, False -> Model(..model, plan: Idle)
    Pick(point), False ->
      case choices(model)(point) {
        Some(plan) -> Model(..model, plan:)
        None -> model
      }
    EndTurn, False ->
      case model.plan {
        Idle | Connect(..) -> advance(model)
        _ -> model
      }
  }
}
