//// Ideal, regulated distribution at a common voltage. One unit of current
//// for one turn supplies one unit of work. Non-negative IDs are real nodes.
//// A load draws fresh current first, then any reachable stored charge.

import gleam/dict.{type Dict}
import gleam/int
import gleam/list
import gleam/result
import gleam/set.{type Set}

/// Residual capacity in each direction. Both directions of a conduit share
/// a single signed current, so an opposite flow first cancels the old one.
pub type Circuit =
  Dict(Int, Dict(Int, Int))

const supply = -1

// Separate source arcs preserve charge when the core can do the work.
const reserve = -2

fn exits(net: Circuit, id: Int) -> Dict(Int, Int) {
  dict.get(net, id) |> result.unwrap(dict.new())
}

/// Capacity still available in this direction, including any cancellable flow.
pub fn capacity(net: Circuit, a: Int, b: Int) -> Int {
  dict.get(exits(net, a), b) |> result.unwrap(0)
}

fn put(net: Circuit, a: Int, b: Int, amount: Int) -> Circuit {
  dict.insert(net, a, dict.insert(exits(net, a), b, amount))
}

/// Add a generator to the turn's common source.
pub fn generate(net: Circuit, id: Int, output: Int) -> Circuit {
  put(net, supply, id, output)
}

/// Connect a pair of nodes. A boundary line can terminate at a rival but
/// cannot draw from their network.
pub fn link(net: Circuit, a: Int, b: Int, rating: Int, two_way: Bool) -> Circuit {
  let net = put(net, a, b, rating)
  case two_way {
    True -> put(net, b, a, rating)
    False -> net
  }
}

/// Attach a turn's spendable junction charges as secondary sources.
pub fn with_charge(net: Circuit, charge: Dict(Int, Int)) -> Circuit {
  dict.insert(net, reserve, charge)
}

/// The unspent charge by junction, after committed flows.
pub fn charges(net: Circuit) -> Dict(Int, Int) {
  exits(net, reserve)
}

/// Spare generated energy. Only this part can recharge capacitors.
pub fn unspent(net: Circuit) -> Int {
  exits(net, supply) |> dict.values |> int.sum
}

/// All spendable energy before applying the route to a specific load.
pub fn remaining(net: Circuit) -> Int {
  unspent(net) + int.sum(dict.values(charges(net)))
}

/// One reachability pass finds every possible one-unit load, including
/// routes that would redirect supply through a parallel branch.
pub fn reachable(net: Circuit) -> Set(Int) {
  let seen = visit(net, set.new(), supply)
  visit(net, seen, reserve)
}

fn visit(net: Circuit, seen: Set(Int), here: Int) -> Set(Int) {
  use reached, id, capacity <- dict.fold(
    exits(net, here),
    set.insert(seen, here),
  )
  case capacity > 0 && !set.contains(reached, id) {
    True -> visit(net, reached, id)
    False -> reached
  }
}

// Breadth-first augmenting paths keep local draws local where possible.
// Reverse residual arcs let later builds reroute earlier work through loops.
fn path(
  net: Circuit,
  targets: List(Int),
  queue: List(List(Int)),
  seen: Set(Int),
) -> List(Int) {
  case queue {
    [] -> []
    [[here, ..] as route, ..rest] ->
      case list.contains(targets, here) {
        True -> route
        False -> {
          let next =
            dict.to_list(exits(net, here))
            |> list.filter_map(fn(pair) {
              let #(id, cap) = pair
              case cap > 0 && !set.contains(seen, id) {
                True -> Ok(id)
                False -> Error(Nil)
              }
            })
          let routes = list.map(next, fn(id) { [id, ..route] })
          path(
            net,
            targets,
            list.append(rest, routes),
            list.fold(next, seen, set.insert),
          )
        }
      }
    [[], ..rest] -> path(net, targets, rest, seen)
  }
}

fn send(net: Circuit, route: List(Int), limit: Int) -> #(Circuit, Int) {
  case route {
    [b, a, ..tail] -> {
      let forward = capacity(net, a, b)
      let #(net, sent) = send(net, [a, ..tail], int.min(limit, forward))
      let updated = put(net, a, b, forward - sent)
      // A source is never a route between nodes. Conduits keep reverse
      // arcs so a later draw can still reroute earlier work.
      let updated = case a < 0 {
        True -> updated
        False -> put(updated, b, a, capacity(net, b, a) + sent)
      }
      #(updated, sent)
    }
    _ -> #(net, limit)
  }
}

fn route(net: Circuit, targets: List(Int)) -> List(Int) {
  case path(net, targets, [[supply]], set.from_list([supply])) {
    [] -> path(net, targets, [[reserve]], set.from_list([reserve]))
    core_path -> core_path
  }
}

/// Deliver up to the requested amount to one site or either end of a line.
/// Callers keep the original circuit if the whole cost could not be paid.
pub fn draw(net: Circuit, targets: List(Int), demand: Int) -> #(Circuit, Int) {
  case demand <= 0 {
    True -> #(net, 0)
    False ->
      case route(net, targets) {
        [] -> #(net, 0)
        route -> {
          let #(net, amount) = send(net, route, demand)
          let #(net, rest) = draw(net, targets, demand - amount)
          #(net, amount + rest)
        }
      }
  }
}

/// Maximum work that can be delivered here without committing a build.
pub fn available(net: Circuit, id: Int) -> Int {
  draw(net, [id], remaining(net)).1
}

/// Feed a crossing from the nearest reachable end. Reserving one lane
/// reduces the residual in both directions. The caller commits both sides
/// together, so an unpowered or already busy line cannot drain its rival.
pub fn intercept(
  net: Circuit,
  a: Int,
  b: Int,
  unit: Int,
) -> Result(Circuit, Nil) {
  let forward = capacity(net, a, b)
  let reverse = capacity(net, b, a)
  case forward >= unit && reverse >= unit {
    False -> Error(Nil)
    True -> {
      let limited =
        net |> put(a, b, forward - unit) |> put(b, a, reverse - unit)
      case draw(limited, [a, b], unit) {
        #(paid, sent) if sent == unit -> Ok(paid)
        _ -> Error(Nil)
      }
    }
  }
}
