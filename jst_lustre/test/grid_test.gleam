import games/grid.{
  type Model, BeginLink, Board, CheckUpgrade, Drop, EndTurn, Link, Node,
  Overload, Pick, PickLink, Pink, Point, Release, Stretch, Teal, Undo, Upgrade,
  update,
}
import games/grid/power
import gleam/dict
import gleam/list
import gleam/option.{None, Some}
import gleam/set
import gleeunit/should

fn next(model: Model) -> Model {
  model |> update(EndTurn) |> update(EndTurn)
}

fn upgrade(model: Model, id: Int) -> Model {
  model |> update(Pick(id)) |> update(CheckUpgrade(True))
}

fn network(nodes: List(grid.Node), links: List(grid.Link)) -> Model {
  let m = grid.init()
  let board =
    Board(
      list.fold(nodes, m.start.nodes, fn(ns, n) { dict.insert(ns, n.id, n) }),
      links,
      [],
    )
  grid.Model(..m, start: board, plan: grid.fresh(board, Teal))
}

fn remaining(model: Model) -> Int {
  power.remaining(model.plan.net)
}

fn opening() -> Model {
  grid.init() |> update(Release(0, Point(254, 331))) |> next
}

pub fn free_placement_costs_one_and_respects_the_circle_test() {
  let m = grid.init()
  remaining(m) |> should.equal(1)
  grid.output(m, Pink) |> should.equal(1)
  upgrade(m, 0).plan |> should.equal(m.plan)
  list.each(
    [
      Point(-1, 310),
      Point(110, 355),
      Point(355, 360),
      Point(314, 560),
      Point(840, 210),
    ],
    fn(p) { update(m, Drop(p)).plan |> should.equal(m.plan) },
  )
  let p = Point(254, 331)
  let placed = update(m, Drop(p))
  remaining(placed) |> should.equal(0)
  grid.node(placed.plan.board, 2) |> should.equal(Node(2, Teal, p, 0))
  grid.pending(placed.plan.board, 2) |> should.be_true
  update(placed, Drop(Point(150, 207))).plan |> should.equal(placed.plan)
  update(placed, CheckUpgrade(True)).plan |> should.equal(placed.plan)
  update(placed, Undo) |> should.equal(m)
  next(placed).start.links |> should.equal([Link(0, 2, 1)])
}

pub fn pulling_clamps_and_unfinished_lines_tick_only_on_the_builders_turn_test() {
  let m = grid.init()
  let far = Point(1250, 360)
  let dragging = update(m, Stretch(0, far))
  dragging.selected |> should.equal(grid.Pulling(0, Point(354, 360)))
  let origin = grid.node(m.start, 0).at
  grid.in_range(origin, grid.limit(origin, Point(815, 659))) |> should.be_true
  let placed = update(dragging, Release(0, far))
  grid.node(placed.plan.board, 2).at |> should.equal(Point(354, 360))
  placed.plan.board.projects |> should.equal([grid.Project(0, 2, 2, 1, True)])
  let opponent = update(placed, EndTurn)
  remaining(opponent) |> should.equal(1)
  opponent.plan.board.projects |> should.equal(placed.plan.board.projects)
  let building = update(opponent, EndTurn)
  remaining(building) |> should.equal(0)
  building.plan.board.projects |> should.equal([grid.Project(0, 2, 2, 0, True)])
  grid.online(building, 2) |> should.be_false
  upgrade(building, 2).plan |> should.equal(building.plan)
  let ready = next(building)
  grid.online(ready, 2) |> should.be_true
  power.available(ready.plan.net, 2) |> should.equal(1)
  remaining(ready) |> should.equal(1)
}

pub fn generation_expires_and_cannot_pay_for_its_own_upgrade_test() {
  let m = next(next(opening()))
  remaining(m) |> should.equal(1)
  let built = upgrade(m, 2)
  remaining(built) |> should.equal(0)
  grid.output(built, Teal) |> should.equal(1)
  update(built, CheckUpgrade(False)).plan |> should.equal(m.plan)
  let ready = next(built)
  remaining(ready) |> should.equal(2)
  grid.output(ready, Teal) |> should.equal(2)
  // Taking this generator offline leaves just one unit. Level 2 costs two.
  upgrade(ready, 2).plan |> should.equal(ready.plan)
  let pink = update(ready, EndTurn)
  remaining(pink) |> should.equal(1)
  upgrade(pink, 2).plan |> should.equal(pink.plan)
}

pub fn upgrade_stops_generation_and_relay_and_preserves_earlier_orders_test() {
  let m =
    network(
      [
        Node(2, Teal, Point(251, 360), 1),
        Node(3, Teal, Point(400, 360), 0),
        Node(4, Teal, Point(251, 222), 2),
      ],
      [Link(0, 2, 1), Link(2, 3, 1), Link(4, 2, 2)],
    )
  let offline = upgrade(m, 2)
  set.contains(offline.plan.upgrades, 2) |> should.be_true
  grid.output(offline, Teal) |> should.equal(3)
  remaining(offline) |> should.equal(1)
  power.available(offline.plan.net, 3) |> should.equal(0)
  update(offline, Release(2, Point(251, 500))).plan
  |> should.equal(offline.plan)
  let closed = update(offline, grid.Cancel)
  closed.selected |> should.equal(grid.Idle)
  closed.plan |> should.equal(offline.plan)
  let on = closed |> update(Pick(2)) |> update(CheckUpgrade(False))
  on.plan |> should.equal(m.plan)
  let busy = update(m, Release(3, Point(530, 360)))
  upgrade(busy, 2).plan |> should.equal(busy.plan)
  grid.node(next(offline).start, 2).level |> should.equal(2)
}

pub fn node_stops_at_five_and_retraced_line_doubles_test() {
  let m =
    network(
      [Node(2, Teal, Point(254, 360), 0), Node(3, Teal, Point(254, 220), 5)],
      [Link(0, 2, 1), Link(3, 2, 8)],
    )
  let boosted =
    list.fold(list.range(1, 5), m, fn(m, level) {
      let n = upgrade(m, 2)
      remaining(n) |> should.equal(6 - level)
      let ready = next(n)
      grid.node(ready.start, 2).level |> should.equal(level)
      ready
    })
  upgrade(boosted, 2).plan |> should.equal(boosted.plan)
  let upgraded =
    list.fold([1, 2, 4, 8], boosted, fn(m, cap) {
      let n = update(m, Release(2, Point(114, 360)))
      grid.line(n.plan.board, 0, 2) |> should.equal(Ok(Link(0, 2, cap)))
      update(n, Release(0, Point(254, 360))).plan |> should.equal(n.plan)
      let ready = next(n)
      grid.line(ready.start, 0, 2) |> should.equal(Ok(Link(0, 2, cap * 2)))
      ready
    })
  list.length(upgraded.start.links) |> should.equal(2)
}

pub fn pulling_uses_the_grabbed_source_and_spends_only_reachable_power_test() {
  let m = network([Node(2, Teal, Point(254, 360), 1)], [Link(0, 2, 1)])
  // This site is nearer to 2, but the explicit pull began at 0.
  let built = update(m, Release(0, Point(227, 540)))
  remaining(built) |> should.equal(0)
  built.plan.board.projects |> should.equal([grid.Project(0, 3, 2, 0, True)])
  grid.line(next(built).start, 0, 3) |> should.equal(Ok(Link(0, 3, 1)))
  let redrawn = update(next(built), Release(3, Point(114, 360)))
  // Old capacity stays usable while rebuilding. The far end can only draw one.
  redrawn.plan.board.projects |> should.equal([grid.Project(3, 0, 2, 1, False)])
  grid.current(redrawn, Link(0, 3, 1)) |> should.equal(1)
  remaining(redrawn) |> should.equal(1)
  grid.line(next(next(redrawn)).start, 0, 3) |> should.equal(Ok(Link(0, 3, 2)))
}

pub fn series_has_a_shared_limit_and_parallel_paths_add_test() {
  let series =
    dict.new()
    |> power.generate(0, 5)
    |> power.link(0, 1, 1, True)
    |> power.link(1, 2, 4, True)
    |> power.link(1, 3, 2, True)
  power.available(series, 2) |> should.equal(1)
  let #(used, paid) = power.draw(series, [2], 1)
  paid |> should.equal(1)
  power.remaining(used) |> should.equal(4)
  power.available(used, 3) |> should.equal(0)
  let parallel =
    series |> power.link(0, 4, 4, True) |> power.link(4, 2, 2, True)
  power.available(parallel, 2) |> should.equal(3)
  let #(drained, paid) = power.draw(parallel, [2], 5)
  paid |> should.equal(3)
  power.remaining(drained) |> should.equal(2)
  power.available(drained, 2) |> should.equal(0)
}

pub fn loads_reroute_through_a_loop_without_creating_energy_test() {
  // The first, short path to 3 uses 1. Reaching 4 later requires sending
  // its unit back across 3–1 and supplying 3 from 2 instead.
  let net =
    dict.new()
    |> power.generate(0, 2)
    |> power.link(0, 1, 1, True)
    |> power.link(1, 3, 1, True)
    |> power.link(0, 2, 1, True)
    |> power.link(2, 5, 1, True)
    |> power.link(5, 3, 1, True)
    |> power.link(1, 4, 1, True)
  let #(first, _) = power.draw(net, [3], 1)
  power.capacity(first, 1, 3) |> should.equal(0)
  let #(second, paid) = power.draw(first, [4], 1)
  paid |> should.equal(1)
  power.capacity(second, 1, 3) |> should.equal(1)
  power.remaining(second) |> should.equal(0)
}

pub fn simultaneous_work_requires_local_power_and_undo_restores_flow_test() {
  let m =
    network(
      [Node(2, Teal, Point(256, 360), 1), Node(3, Teal, Point(402, 360), 0)],
      [Link(0, 2, 1), Link(2, 3, 1)],
    )
  let first = update(m, Release(3, Point(530, 300)))
  remaining(first) |> should.equal(1)
  grid.current(first, Link(2, 3, 1)) |> should.equal(1)
  let blocked = update(first, Release(3, Point(530, 423)))
  blocked.plan |> should.equal(first.plan)
  let funded = update(first, Drop(Point(125, 215)))
  remaining(funded) |> should.equal(0)
  update(funded, Undo).plan |> should.equal(first.plan)
  update(first, Undo).plan |> should.equal(m.plan)
}

pub fn connecting_checks_range_and_prevents_duplicates_test() {
  let m = opening()
  let linking = m |> update(Pick(2)) |> update(BeginLink)
  update(linking, Pick(1)).plan |> should.equal(m.plan)
  let third = m |> update(Drop(Point(175, 466))) |> next
  let linked = third |> update(Pick(2)) |> update(BeginLink) |> update(Pick(3))
  remaining(linked) |> should.equal(0)
  update(linked, Release(2, Point(175, 466))).plan |> should.equal(linked.plan)
  grid.line(next(linked).start, 3, 2) |> should.equal(Ok(Link(2, 3, 1)))
}

pub fn hostile_wire_neither_supplies_nor_relays_enemy_power_test() {
  let board =
    Board(
      dict.from_list([
        #(0, Node(0, Teal, Point(114, 360), 1)),
        #(1, Node(1, Pink, Point(846, 360), 1)),
        #(2, Node(2, Teal, Point(645, 363), 3)),
        #(3, Node(3, Pink, Point(693, 192), 2)),
      ]),
      [Link(2, 1, 8), Link(1, 3, 1)],
      [],
    )
  let attack = grid.circuit(board, Teal)
  power.available(attack, 3) |> should.equal(0)
  power.available(attack, 1) |> should.equal(3)
  power.available(grid.circuit(board, Pink), 1) |> should.equal(2)
}

pub fn reaching_the_enemy_core_requires_more_than_a_single_basic_line_test() {
  let m =
    network(
      [Node(2, Teal, Point(545, 352), 1), Node(3, Teal, Point(694, 360), 1)],
      [Link(2, 3, 1)],
    )
  let contact = update(m, Release(3, Point(846, 360)))
  let ready = next(contact)
  grid.line(ready.start, 3, 1) |> should.equal(Ok(Link(3, 1, 1)))

  let attack = ready |> update(Pick(1)) |> update(Overload)
  attack.plan.overload |> should.equal(None)
  let improved = ready |> update(PickLink(3, 1)) |> update(Upgrade) |> next
  let paid = improved |> update(Pick(1)) |> update(Overload)
  paid.plan.overload |> should.equal(Some(1))
  // The isolated core's output cannot reach this fight.
  remaining(paid) |> should.equal(1)
  update(paid, Undo).plan |> should.equal(improved.plan)
  let won = update(paid, EndTurn)
  grid.won(won.start) |> should.be_true
  grid.active(won) |> should.equal(Teal)
  update(won, EndTurn) |> should.equal(won)
  update(won, grid.Restart) |> should.equal(grid.init())
}

pub fn pink_can_reverse_a_shared_line_and_capture_a_generator_test() {
  let m =
    network(
      [
        Node(2, Teal, Point(302, 350), 0),
        Node(3, Pink, Point(639, 360), 2),
        Node(4, Teal, Point(490, 362), 1),
      ],
      [Link(0, 2, 1), Link(1, 3, 1), Link(2, 4, 1)],
    )
  let pink = m |> update(Release(4, Point(639, 360))) |> update(EndTurn)

  grid.active(pink) |> should.equal(Pink)
  grid.defense(pink, 4) |> should.equal(2)
  let ready =
    list.fold([1, 2], pink, fn(m, _) {
      m |> update(PickLink(3, 4)) |> update(Upgrade) |> next
    })
  let paid = ready |> update(Pick(4)) |> update(Overload)
  grid.current(paid, Link(4, 3, 4)) |> should.equal(-3)
  remaining(paid) |> should.equal(0)
  let after = update(paid, EndTurn)
  grid.active(after) |> should.equal(Teal)
  grid.won(after.start) |> should.be_false
  grid.node(after.start, 4) |> should.equal(Node(4, Pink, Point(490, 362), 0))
  grid.line(after.start, 2, 4) |> should.equal(Error(Nil))
  grid.line(after.start, 3, 4) |> should.equal(Ok(Link(4, 3, 4)))
  power.available(after.plan.net, 4) |> should.equal(0)
}

pub fn restart_and_keyboard_placement_test() {
  let placed =
    grid.init()
    |> update(grid.Tray)
    |> update(grid.Nudge(0, 12))
    |> update(grid.Tray)
  grid.node(placed.plan.board, 2).at |> should.equal(Point(258, 372))
  update(placed, grid.Restart) |> should.equal(placed)
  let confirm = update(placed, grid.ConfirmRestart(True))
  update(confirm, EndTurn) |> should.equal(confirm)
  update(confirm, grid.Restart) |> should.equal(grid.init())
}
