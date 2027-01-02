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
      set.new(),
    )
  grid.Model(..m, start: board, plan: grid.fresh(board, Teal))
}

fn remaining(model: Model) -> Int {
  power.remaining(model.plan.net)
}

fn opening() -> Model {
  grid.init() |> update(Release(0, Point(254, 331))) |> next
}

// Stored costs and flows use hundredths. A level 1 core has 400 per turn.
pub fn short_pulls_use_exact_distance_with_no_segment_price_jump_test() {
  let m = grid.init()
  remaining(m) |> should.equal(400)
  grid.output(m, Pink) |> should.equal(400)
  upgrade(m, 0).plan |> should.equal(m.plan)
  list.each(
    [Point(-1, 310), Point(110, 355), Point(940, 560), Point(840, 305)],
    fn(p) { update(m, Drop(p)).plan |> should.equal(m.plan) },
  )
  list.each([159, 160, 161], fn(length) {
    let site = Point(114 + length, 360)
    let placed = update(m, Drop(site))
    remaining(placed) |> should.equal(400 - length)
    grid.node(placed.plan.board, 2) |> should.equal(Node(2, Teal, site, 0))
    grid.pending(placed.plan.board, 2) |> should.be_true
    update(placed, CheckUpgrade(True)).plan |> should.equal(placed.plan)
    update(placed, Undo) |> should.equal(m)
    next(placed).start.links |> should.equal([Link(0, 2, 1)])
  })
  let two = m |> update(Drop(Point(274, 360))) |> update(Drop(Point(114, 200)))
  remaining(two) |> should.equal(80)
  let third = update(two, Drop(Point(114, 510)))
  remaining(third) |> should.equal(0)
  grid.project(third.plan.board, 0, 4)
  |> should.equal(Ok(grid.Project(0, 4, 150, 70, True)))
  grid.online(third, 4) |> should.be_false
}

pub fn a_partial_turn_does_not_make_every_future_turn_look_slow_test() {
  let m = grid.init() |> update(Release(0, Point(504, 360)))
  remaining(m) |> should.equal(10)
  let assert Ok(q) = grid.preview(m, Some(0), Point(114, 510))
  grid.turns(m, q) |> should.equal(2)
  let started = update(m, Release(0, Point(114, 510)))
  remaining(next(started)) |> should.equal(260)
}

pub fn long_conduits_extend_on_owner_turns_without_a_range_limit_test() {
  let m = grid.init()
  let far = Point(722, 360)
  let dragging = update(m, Stretch(0, far))
  dragging.selected |> should.equal(grid.Pulling(0, far))
  let placed = update(dragging, Release(0, far))
  grid.node(placed.plan.board, 2).at |> should.equal(far)
  update(m, Drop(far)).plan |> should.equal(placed.plan)
  placed.plan.board.projects
  |> should.equal([grid.Project(0, 2, 608, 208, True)])
  let opponent = update(placed, EndTurn)
  remaining(opponent) |> should.equal(400)
  opponent.plan.board.projects |> should.equal(placed.plan.board.projects)
  let finished = update(opponent, EndTurn)
  remaining(finished) |> should.equal(192)
  finished.plan.board.projects
  |> should.equal([grid.Project(0, 2, 608, 0, True)])
  grid.online(finished, 2) |> should.be_false
  upgrade(finished, 2).plan |> should.equal(finished.plan)
  let ready = next(finished)
  grid.online(ready, 2) |> should.be_true
  grid.available(ready, 2) |> should.equal(100)
  remaining(ready) |> should.equal(400)
}

pub fn generation_expires_and_cannot_pay_for_its_own_upgrade_test() {
  let m = next(next(opening()))
  remaining(m) |> should.equal(400)
  let built = upgrade(m, 2)
  remaining(built) |> should.equal(300)
  grid.output(built, Teal) |> should.equal(400)
  update(built, CheckUpgrade(False)).plan |> should.equal(m.plan)
  let ready = next(built)
  remaining(ready) |> should.equal(800)
  grid.output(ready, Teal) |> should.equal(800)
  // While offline only one unit can arrive through the old conduit.
  upgrade(ready, 2).plan |> should.equal(ready.plan)
  let pink = update(ready, EndTurn)
  remaining(pink) |> should.equal(400)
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
  grid.output(offline, Teal) |> should.equal(1200)
  remaining(offline) |> should.equal(1000)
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
      remaining(n) |> should.equal(2400 - level * 100)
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
  let built = update(m, Release(0, Point(234, 520)))
  remaining(built) |> should.equal(600)
  built.plan.board.projects |> should.equal([grid.Project(0, 3, 200, 0, True)])
  let ready = next(built)
  grid.line(ready.start, 0, 3) |> should.equal(Ok(Link(0, 3, 1)))
  let redrawn = update(ready, Release(3, Point(114, 360)))
  // Old capacity stays usable while rebuilding. The far end can only draw one.
  redrawn.plan.board.projects
  |> should.equal([grid.Project(3, 0, 200, 100, False)])
  grid.current(redrawn, Link(0, 3, 1)) |> should.equal(100)
  remaining(redrawn) |> should.equal(700)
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
  remaining(first) |> should.equal(700)
  grid.current(first, Link(2, 3, 1)) |> should.equal(100)
  let blocked = update(first, Release(3, Point(530, 423)))
  blocked.plan |> should.equal(first.plan)
  let funded = update(first, Drop(Point(114, 215)))
  remaining(funded) |> should.equal(555)
  update(funded, Undo).plan |> should.equal(first.plan)
  update(first, Undo).plan |> should.equal(m.plan)
}

pub fn connecting_distant_endpoints_and_preventing_duplicate_orders_test() {
  let m = opening()
  let linking = m |> update(Pick(2)) |> update(BeginLink)
  let distant = update(linking, Pick(1))
  distant.plan.board.projects
  |> should.equal([grid.Project(2, 1, 593, 493, False)])
  let third = m |> update(Drop(Point(175, 466))) |> next
  let linked = third |> update(Pick(2)) |> update(BeginLink) |> update(Pick(3))
  remaining(linked) |> should.equal(300)
  update(linked, Release(2, Point(175, 466))).plan |> should.equal(linked.plan)
  grid.line(next(next(linked)).start, 3, 2) |> should.equal(Ok(Link(2, 3, 1)))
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
      set.new(),
    )
  let attack = grid.circuit(board, Teal)
  power.available(attack, 3) |> should.equal(0)
  power.available(attack, 1) |> should.equal(800)
  power.available(grid.circuit(board, Pink), 1) |> should.equal(500)
}

pub fn a_core_requires_five_delivered_power_and_a_wide_enough_route_test() {
  let m =
    network(
      [Node(2, Teal, Point(545, 352), 1), Node(3, Teal, Point(694, 360), 1)],
      [Link(2, 3, 1), Link(3, 1, 4)],
    )
  let attack = m |> update(Pick(1)) |> update(Overload)
  attack.plan.overload |> should.equal(None)
  let improved = m |> update(PickLink(3, 1)) |> update(Upgrade) |> next |> next
  let paid = improved |> update(Pick(1)) |> update(Overload)
  paid.plan.overload |> should.equal(Some(1))
  remaining(paid) |> should.equal(700)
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
      [Link(0, 2, 1), Link(1, 3, 1), Link(2, 4, 1), Link(4, 3, 8)],
    )
  let pink = update(m, EndTurn)
  grid.active(pink) |> should.equal(Pink)
  grid.defense(pink, 4) |> should.equal(500)
  let paid = pink |> update(Pick(4)) |> update(Overload)
  grid.current(paid, Link(4, 3, 8)) |> should.equal(-600)
  remaining(paid) |> should.equal(600)
  let after = update(paid, EndTurn)
  grid.active(after) |> should.equal(Teal)
  grid.won(after.start) |> should.be_false
  grid.node(after.start, 4) |> should.equal(Node(4, Pink, Point(490, 362), 0))
  grid.line(after.start, 2, 4) |> should.equal(Error(Nil))
  grid.line(after.start, 3, 4) |> should.equal(Ok(Link(4, 3, 8)))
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

fn crossed() -> Model {
  network(
    [
      Node(2, Teal, Point(734, 360), 0),
      Node(3, Pink, Point(420, 156), 1),
      Node(4, Pink, Point(420, 558), 0),
    ],
    [Link(0, 2, 1), Link(3, 4, 1)],
  )
}

pub fn opposing_currents_cancel_and_switches_are_reversible_test() {
  let m = crossed()
  let t = Link(0, 2, 1)
  let p = Link(3, 4, 1)
  m.plan.supply.crossings
  |> should.equal([grid.Crossing(Point(420, 360), t, p, True)])
  grid.capacity(m, t) |> should.equal(0)
  grid.available(m, 2) |> should.equal(0)
  grid.defense(m, 3) |> should.equal(300)
  remaining(m) |> should.equal(300)
  let selected = update(m, grid.InspectClash(0))
  update(selected, grid.ToggleLine(3, 4)).plan |> should.equal(m.plan)
  let open = update(selected, grid.ToggleLine(2, 0))
  remaining(open) |> should.equal(400)
  grid.available(open, 2) |> should.equal(0)
  grid.defense(open, 4) |> should.equal(100)
  update(open, Undo).plan |> should.equal(m.plan)
  let resumed = next(open)
  grid.paused(resumed.start, t) |> should.be_true
  update(resumed, grid.ToggleLine(0, 2)).plan |> should.equal(m.plan)
  let spent = update(resumed, Release(0, Point(114, 500)))
  update(spent, grid.ToggleLine(2, 0)).plan |> should.equal(spent.plan)
}

pub fn a_switch_can_release_the_last_unit_of_a_blockaded_core_test() {
  let m =
    network(
      [
        Node(2, Teal, Point(732, 360), 0),
        Node(3, Pink, Point(243, 156), 1),
        Node(4, Pink, Point(243, 558), 0),
        Node(5, Pink, Point(373, 156), 1),
        Node(6, Pink, Point(373, 558), 0),
        Node(7, Pink, Point(503, 156), 1),
        Node(8, Pink, Point(503, 558), 0),
        Node(9, Pink, Point(633, 156), 1),
        Node(10, Pink, Point(633, 558), 0),
      ],
      [
        Link(0, 2, 4),
        Link(3, 4, 1),
        Link(5, 6, 1),
        Link(7, 8, 1),
        Link(9, 10, 1),
      ],
    )
  remaining(m) |> should.equal(0)
  remaining(update(m, grid.ToggleLine(0, 2))) |> should.equal(400)
}

pub fn crossing_cannot_spend_the_same_lane_twice_or_draw_from_a_dead_line_test() {
  let t = Link(2, 3, 2)
  let m =
    network(
      [
        Node(2, Teal, Point(178, 212), 3),
        Node(3, Teal, Point(742, 212), 0),
        Node(4, Pink, Point(304, 85), 2),
        Node(5, Pink, Point(304, 500), 0),
        Node(6, Pink, Point(530, 85), 0),
        Node(7, Pink, Point(530, 500), 0),
        Node(8, Teal, Point(180, 420), 1),
        Node(9, Teal, Point(180, 90), 0),
      ],
      [t, Link(4, 5, 1), Link(6, 7, 1), Link(8, 9, 1)],
    )
  // The second Pink line is dead. The third intersection is friendly.
  list.length(m.plan.supply.crossings) |> should.equal(2)
  list.filter(m.plan.supply.crossings, fn(c) { c.live })
  |> list.length
  |> should.equal(1)
  grid.capacity(m, t) |> should.equal(100)
  grid.available(m, 2) |> should.equal(1100)
  grid.available(m, 3) |> should.equal(100)
  grid.current(m, t) |> should.equal(0)
  let paid = update(m, Release(3, Point(681, 330)))
  grid.current(paid, t) |> should.equal(100)
  grid.available(paid, 3) |> should.equal(0)
  grid.available(paid, 2) |> should.equal(1000)
  grid.available(paid, 4) |> should.equal(700)
  update(paid, Undo).plan |> should.equal(m.plan)
  let m =
    network(
      [
        Node(2, Teal, Point(710, 360), 3),
        Node(3, Pink, Point(380, 122), 2),
        Node(4, Pink, Point(380, 520), 0),
        Node(5, Pink, Point(530, 122), 2),
        Node(6, Pink, Point(530, 520), 0),
      ],
      [Link(0, 2, 1), Link(3, 4, 1), Link(5, 6, 1)],
    )
  remaining(m) |> should.equal(1500)
  { grid.defense(m, 3) + grid.defense(m, 5) } |> should.equal(1500)
}

pub fn crossing_geometry_ignores_contacts_and_projects_test() {
  let a = Point(100, 100)
  let b = Point(400, 400)
  grid.intersection(a, b, b, Point(300, 440)) |> should.equal(None)
  grid.intersection(a, b, Point(300, 300), Point(600, 600))
  |> should.equal(None)
  grid.intersection(a, b, Point(200, 200), Point(200, 600))
  |> should.equal(None)
  grid.intersection(a, b, Point(100, 400), Point(400, 100))
  |> should.equal(Some(Point(250, 250)))
  let m =
    network(
      [Node(2, Pink, Point(420, 140), 1), Node(3, Pink, Point(420, 570), 0)],
      [Link(2, 3, 1)],
    )
  let at = Point(726, 360)
  let assert Ok(q) = grid.preview(m, Some(0), at)
  grid.turns(m, q) |> should.equal(2)
  grid.crossings_ahead(m, q) |> should.equal([Point(420, 360)])
  let started = update(m, Release(0, at))
  next(started).plan.supply.crossings |> should.equal([])
  next(next(started)).plan.supply.crossings |> list.length |> should.equal(1)
}

pub fn a_selected_target_reports_the_real_bottleneck_without_spending_energy_test() {
  let m =
    network(
      [
        Node(2, Teal, Point(395, 330), 1),
        Node(3, Pink, Point(625, 330), 1),
        Node(4, Pink, Point(675, 560), 1),
      ],
      [
        Link(0, 2, 1),
        Link(2, 3, 2),
        Link(0, 3, 1),
        Link(1, 3, 4),
        Link(4, 3, 2),
      ],
    )
  let m = update(m, Release(0, Point(114, 60)))
  let d = grid.delivery(m, 3)
  d.amount |> should.equal(300)
  remaining(m) |> should.equal(500)
  grid.available(m, 3) |> should.equal(1000)
  grid.bottleneck(m, d, Link(2, 3, 2)) |> should.be_true
  let selected = m |> update(Pick(3)) |> update(grid.ShowLayer(grid.Conduits))
  selected.plan |> should.equal(m.plan)
  selected.selected |> should.equal(grid.Focus(3))
}
