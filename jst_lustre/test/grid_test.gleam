import games/grid.{
  type Model, type Point, Connect, EndTurn, Node, Pick, Pink, Point, Teal,
  update,
}
import gleam/dict
import gleam/list
import gleam/option.{Some}
import gleam/set
import gleeunit/should

const c3 = Point(2, 2)

const c5 = Point(2, 4)

const d4 = Point(3, 3)

const e4 = Point(4, 3)

const f4 = Point(5, 3)

const g3 = Point(6, 2)

fn node(model: Model, p: Point) -> grid.Node {
  let assert Ok(n) = dict.get(model.board, p)
  n
}

fn plan(model: Model, from: Point, to: Point) -> Model {
  model |> update(Pick(from)) |> update(Pick(to))
}

fn build(model: Model, from: Point, to: Point) -> Model {
  let proposed = plan(model, from, to)
  proposed.plan |> should.equal(Connect(from, to))
  update(proposed, EndTurn)
}

pub fn either_endpoint_can_start_a_reversible_build_test() {
  let start = grid.init()
  let site = update(start, Pick(d4))
  site.board |> should.equal(start.board)
  dict.get(grid.preview(site), d4) |> should.equal(Ok(Node(Teal, 0, [])))
  update(site, EndTurn) |> should.equal(site)
  let proposed = update(site, Pick(c3))
  proposed |> should.equal(plan(start, c3, d4))
  update(proposed, Pick(c5)) |> should.equal(proposed)
  update(proposed, grid.Undo) |> should.equal(start)
  let next = update(proposed, EndTurn)
  grid.active(next) |> should.equal(Pink)
  node(next, d4) |> should.equal(Node(Teal, 2, []))
  node(next, c3) |> should.equal(Node(Teal, 2, [d4]))
  node(next, g3) |> should.equal(node(start, g3))
}

pub fn only_local_acyclic_links_from_live_nodes_are_legal_test() {
  let start = grid.init()
  list.each([Point(-1, 3), Point(9, 3), e4, g3], fn(p) {
    update(start, Pick(p)) |> should.equal(start)
  })
  let b3 = Point(1, 2)
  plan(start, b3, c3).plan |> should.equal(grid.Source(b3))
  plan(start, c3, b3).plan |> should.equal(grid.Source(c3))
  plan(start, c3, e4).plan |> should.equal(grid.Source(c3))
  plan(start, c3, c3) |> should.equal(start)
}

pub fn a_fork_keeps_its_remainder_and_relays_only_old_supply_test() {
  let a4 = grid.core(Teal)
  let b4 = Point(1, 3)
  let model = build(grid.init(), a4, b4)
  node(model, a4).supply |> should.equal(1 + grid.production)
  node(model, b4).supply |> should.equal(1)
  node(model, Point(1, 2)).supply |> should.equal(1)
  node(model, c3).supply |> should.equal(4)
}

fn merged() -> Model {
  grid.init()
  |> build(c3, d4)
  |> update(EndTurn)
  |> build(c5, d4)
}

pub fn converging_lines_can_break_through_a_defense_test() {
  let model = merged()
  node(model, d4).supply |> should.equal(8)
  let attack = model |> build(g3, f4) |> build(d4, e4) |> plan(f4, e4)
  grid.delivery(attack) |> should.equal(Some(grid.Delivery(f4, e4, 4, Some(8))))
  let defended = update(attack, EndTurn)
  node(defended, e4) |> should.equal(Node(Teal, 4, []))
  node(defended, f4) |> should.equal(Node(Pink, 2, []))
  let captured = build(defended, e4, f4)
  node(captured, f4) |> should.equal(Node(Teal, 2, []))
  node(captured, g3).outlets |> should.equal([])
  node(captured, e4).outlets |> should.equal([f4])
}

pub fn a_tie_empties_the_defender_without_taking_its_node_test() {
  let model =
    grid.init()
    |> build(c3, d4)
    |> build(g3, f4)
    |> build(d4, e4)
    |> build(f4, e4)
  node(model, e4) |> should.equal(Node(Teal, 0, []))
  node(model, f4).outlets |> should.equal([])
  node(model, d4).outlets |> should.equal([e4])
}

pub fn a_cut_branch_stops_until_reconnected_test() {
  let h3 = Point(7, 2)
  let g4 = Point(6, 3)
  let model =
    merged()
    |> update(EndTurn)
    |> build(d4, e4)
    |> update(EndTurn)
    |> build(e4, f4)
    |> update(EndTurn)
    |> build(f4, g4)
    |> update(EndTurn)
    |> build(g4, h3)
  let live = grid.powered(model.board, Pink)
  set.contains(live, g3) |> should.be_false
  update(model, Pick(g3)) |> should.equal(model)
  let h4 = Point(7, 3)
  let bridge = build(model, grid.core(Pink), h4)
  node(bridge, g3) |> should.equal(node(model, g3))
  let reconnected = bridge |> update(EndTurn) |> build(h4, g3)
  set.contains(grid.powered(reconnected.board, Pink), g3) |> should.be_true
  node(reconnected, g3).supply |> should.equal(node(model, g3).supply + 2)
}

pub fn core_capture_ends_play_and_restart_clears_the_match_test() {
  let g4 = Point(6, 3)
  let h4 = Point(7, 3)
  let won =
    list.fold(
      [#(d4, e4), #(e4, f4), #(f4, g4), #(g4, h4), #(h4, grid.core(Pink))],
      merged(),
      fn(model, link) { model |> update(EndTurn) |> build(link.0, link.1) },
    )
  grid.won(won.board) |> should.be_true
  grid.active(won) |> should.equal(Teal)
  update(won, EndTurn) |> should.equal(won)
  update(won, Pick(c3)) |> should.equal(won)
  update(won, grid.Restart) |> should.equal(grid.init())
}

pub fn restarting_an_active_match_requires_confirmation_test() {
  let model = merged()
  update(model, grid.Restart) |> should.equal(model)
  let confirming = update(model, grid.ConfirmRestart(True))
  update(confirming, EndTurn) |> should.equal(confirming)
  update(confirming, grid.ConfirmRestart(False)) |> should.equal(model)
  update(confirming, grid.Restart) |> should.equal(grid.init())
}
