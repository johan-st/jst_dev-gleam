import games/grid.{
  type Model, BeginLink, Board, CheckUpgrade, Drop, EndTurn, Install, Link, Node,
  Pick, Pink, Point, Release, Shield, Shooter, Stretch, Teal, Undo, update,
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
      set.new(),
      dict.new(),
      dict.new(),
      dict.new(),
      dict.new(),
      dict.new(),
      grid.tech(),
    )
  grid.Model(..m, start: board, plan: grid.fresh(board, Teal))
}

fn remaining(model: Model) -> Int {
  power.unspent(model.plan.net)
}

fn opening() -> Model {
  grid.init() |> update(Release(0, Point(254, 331))) |> next
}

fn batteries(m: Model, ids: List(Int)) -> Model {
  let b =
    Board(
      ..m.start,
      devices: list.fold(ids, m.start.devices, fn(devices, id) {
        dict.insert(devices, id, grid.trained(grid.Accumulator))
      }),
    )
  grid.Model(..m, start: b, plan: grid.fresh(b, Teal))
}

// Stored costs and flows use hundredths. Each core starts at 400 per turn.
pub fn construction_rounds_once_to_the_next_dot_test() {
  let m = grid.init()
  remaining(m) |> should.equal(400)
  grid.output(m, Pink) |> should.equal(400)
  list.each(
    [Point(-1, 310), Point(110, 355), Point(940, 560), Point(840, 305)],
    fn(p) { update(m, Drop(p)).plan |> should.equal(m.plan) },
  )
  list.each([159, 160, 161], fn(length) {
    let site = Point(114 + length, 360)
    let placed = update(m, Drop(site))
    remaining(placed)
    |> should.equal(400 - 100 - grid.dots(length) * grid.dot_energy)
    grid.node(placed.plan.board, 2) |> should.equal(Node(2, Teal, site, 0))
    grid.pending(placed.plan.board, 2) |> should.be_true
    update(placed, CheckUpgrade(True)).plan |> should.equal(placed.plan)
    update(placed, Undo) |> should.equal(m)
    next(placed).start.links |> should.equal([Link(0, 2, 1)])
  })
  let two = m |> update(Drop(Point(274, 360))) |> update(Drop(Point(114, 200)))
  remaining(two) |> should.equal(0)
  two.plan.board.projects
  |> should.equal([
    grid.Project(0, 2, 260, 60, True),
    grid.Project(0, 3, 260, 60, True),
  ])
  let third = update(two, Drop(Point(114, 510)))
  remaining(third) |> should.equal(0)
  list.map(third.plan.board.projects, grid.assigned(third, _))
  |> should.equal([140, 130, 130])
  grid.online(third, 4) |> should.be_false
  update(third, Undo).plan |> should.equal(two.plan)
  remaining(next(third)) |> should.equal(30)
}

pub fn adding_work_recalculates_earlier_orders_and_the_turn_estimate_test() {
  let m = grid.init() |> update(Release(0, Point(404, 360)))
  remaining(m) |> should.equal(10)
  let assert Ok(q) = grid.preview(m, Some(0), Point(114, 510))
  grid.turns(m, q) |> should.equal(2)
  let started = update(m, Release(0, Point(114, 510)))
  list.map(started.plan.board.projects, grid.assigned(started, _))
  |> should.equal([200, 200])
  remaining(next(started)) |> should.equal(160)
  let long = update(grid.init(), Release(0, Point(714, 360)))
  let assert Ok(q) = grid.preview(long, Some(0), Point(714, 560))
  grid.turns(long, q) |> should.equal(4)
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
  |> should.equal([grid.Project(0, 2, 710, 310, True)])
  let opponent = update(placed, EndTurn)
  remaining(opponent) |> should.equal(400)
  opponent.plan.board.projects |> should.equal(placed.plan.board.projects)
  let finished = update(opponent, EndTurn)
  remaining(finished) |> should.equal(90)
  finished.plan.board.projects
  |> should.equal([grid.Project(0, 2, 710, 0, True)])
  grid.online(finished, 2) |> should.be_false
  upgrade(finished, 2).plan |> should.equal(finished.plan)
  let ready = next(finished)
  grid.online(ready, 2) |> should.be_true
  grid.available(ready, 2) |> should.equal(100)
  remaining(ready) |> should.equal(400)
}

pub fn upgrade_mode_persists_until_stopped_test() {
  let m = grid.init()
  grid.can_upgrade(m, 0) |> should.be_true
  grid.can_upgrade(m, 1) |> should.be_false
  let dark = upgrade(m, 0)
  grid.offline(dark, Teal) |> should.be_true
  remaining(dark) |> should.equal(0)
  update(dark, Undo).plan |> should.equal(m.plan)
  let both = dark |> update(EndTurn) |> upgrade(1) |> update(EndTurn)
  grid.offline(both, Pink) |> should.be_true
  grid.offline(both, Teal) |> should.be_true
  grid.node(both.start, 0).invest |> should.equal(400)
  let later = next(both)
  grid.node(later.start, 0).invest |> should.equal(400 + grid.production(400))
  let active = later |> update(Pick(0)) |> update(CheckUpgrade(False))
  remaining(active) |> should.equal(grid.production(400 + grid.production(400)))
  grid.offline(active, Teal) |> should.be_false
  grid.offline(active, Pink) |> should.be_true
}

pub fn continuous_work_is_shared_with_construction_and_preserved_test() {
  let m = network([Node(2, Teal, Point(300, 360), 0)], [Link(0, 2, 4)])
  let dark = upgrade(m, 2)
  grid.online(dark, 2) |> should.be_false
  let shared = update(dark, Release(0, Point(114, 160)))
  list.map(shared.plan.board.projects, grid.assigned(shared, _))
  |> should.equal([200, 200])
  let ready = next(shared)
  grid.node(ready.start, 2).invest |> should.equal(200)
  grid.health(ready.start, 2) |> should.equal(6)
  let active = ready |> update(Pick(2)) |> update(CheckUpgrade(False))
  grid.online(active, 2) |> should.be_true
  let gun = active |> update(Install(Shooter)) |> next
  grid.reach(gun.start, 2) |> should.equal(200)
  let changed = gun |> update(Pick(2)) |> update(Install(Shield)) |> next
  grid.span(changed.start, 2) |> should.equal(100)
  grid.reach(changed.start, 2) |> should.equal(200)
  let bank =
    changed |> update(Pick(2)) |> update(Install(grid.Accumulator)) |> next
  grid.reach(bank.start, 2) |> should.equal(200)
  grid.span(bank.start, 2) |> should.equal(100)
  grid.storage_size(bank.start, 2) |> should.equal(200)
  let removed =
    changed
    |> update(Pick(2))
    |> update(grid.Show(grid.ConfirmDestroy))
    |> update(grid.Destroy)
  dict.has_key(removed.plan.board.nodes, 2) |> should.be_false
  grid.line(removed.plan.board, 0, 2) |> should.equal(Error(Nil))
  update(removed, Undo).plan |> should.equal(changed.plan)
}

pub fn equal_upgrade_gains_double_the_bill_test() {
  list.map([0, 600, 1800, 4200], grid.production)
  |> should.equal([400, 800, 1200, 1600])
  let n = Node(2, Teal, Point(314, 360), 1800)
  grid.max_hp(n) |> should.equal(9)
  let m = network([n], [Link(0, 2, 1)])
  grid.reach(m.start, 2) |> should.equal(0)
  grid.span(m.start, 2) |> should.equal(0)
  grid.storage_size(m.start, 2) |> should.equal(0)
  let b =
    Board(
      ..m.start,
      devices: dict.from_list([#(2, grid.Skills(300, 600, 200))]),
    )
  grid.reach(b, 2) |> should.equal(200)
  grid.span(b, 2) |> should.equal(100)
  grid.storage_size(b, 2) |> should.equal(200)
  let weak = Board(..b, debt: dict.from_list([#(2, 375)]))
  grid.span(weak, 2) |> should.equal(58)
  let empty = Board(..b, debt: dict.from_list([#(2, 600)]))
  grid.span(empty, 2) |> should.equal(0)
  grid.wall_hit(empty, n, Point(114, 360), Point(846, 360))
  |> should.equal(None)
}

pub fn every_dot_extends_stats_test() {
  let n = Node(2, Teal, Point(314, 360), 10)
  grid.production(10) |> should.equal(410)
  let m = network([n], [Link(0, 2, 1)])
  let b =
    Board(..m.start, devices: dict.from_list([#(2, grid.Skills(10, 30, 10))]))
  grid.reach(b, 2) |> should.equal(41)
  grid.span(b, 2) |> should.equal(12)
  grid.storage_size(b, 2) |> should.equal(12)
  let t = grid.Tech(..grid.tech(), fractions: dict.from_list([#(#(0, 2), 10)]))
  grid.width_of(Board(..m.start, tech: t), Link(0, 2, 1)) |> should.equal(106)
}

pub fn pulling_uses_the_grabbed_source_and_spends_only_reachable_power_test() {
  let m = network([Node(2, Teal, Point(254, 360), 0)], [Link(0, 2, 1)])
  // This site is nearer to 2, but the explicit pull began at 0.
  let built = update(m, Release(0, Point(234, 520)))
  remaining(built) |> should.equal(100)
  built.plan.board.projects |> should.equal([grid.Project(0, 3, 300, 0, True)])
  let ready = next(built)
  grid.line(ready.start, 0, 3) |> should.equal(Ok(Link(0, 3, 1)))
  let redrawn = update(ready, Release(3, Point(114, 360)))
  redrawn.plan |> should.equal(ready.plan)
  remaining(redrawn) |> should.equal(400)
  grid.capacity(redrawn, Link(0, 3, 1)) |> should.equal(100)
  let later = next(redrawn)
  dict.get(later.start.tech.fractions, #(0, 3)) |> should.equal(Ok(10))
}

pub fn push_splits_equally_even_when_only_one_branch_draws_power_test() {
  let m =
    network(
      [Node(2, Teal, Point(314, 360), 0), Node(3, Teal, Point(114, 560), 0)],
      [Link(0, 2, 1), Link(3, 0, 1)],
    )
  let busy = m |> update(Pick(2)) |> update(Install(Shooter))
  busy.plan.pushes |> should.equal(m.plan.pushes)
  dict.get(busy.plan.pushes, #(0, 2)) |> should.equal(Ok(grid.Push(200, 100)))
  dict.get(busy.plan.pushes, #(0, 3)) |> should.equal(Ok(grid.Push(200, 100)))
  remaining(busy) |> should.equal(300)
  let after = next(busy)
  after.start.tech.fractions
  |> should.equal(dict.from_list([#(#(0, 2), 10), #(#(0, 3), 10)]))
  let one = update(m, grid.ToggleLine(0, 2))
  dict.get(one.plan.pushes, #(0, 3)) |> should.equal(Ok(grid.Push(400, 300)))
  dict.has_key(one.plan.pushes, #(0, 2)) |> should.be_false
  update(one, Undo).plan |> should.equal(m.plan)
}

pub fn only_transmitted_push_splits_again_at_a_relay_test() {
  let m =
    network(
      [
        Node(2, Teal, Point(314, 360), 0),
        Node(3, Teal, Point(514, 360), 0),
        Node(4, Teal, Point(314, 560), 0),
      ],
      [Link(3, 2, 1), Link(2, 0, 3), Link(2, 4, 1), Link(3, 4, 1)],
    )
  dict.get(m.plan.pushes, #(0, 2)) |> should.equal(Ok(grid.Push(400, 100)))
  dict.get(m.plan.pushes, #(2, 3)) |> should.equal(Ok(grid.Push(150, 50)))
  dict.get(m.plan.pushes, #(2, 4)) |> should.equal(Ok(grid.Push(150, 50)))
  dict.get(m.plan.pushes, #(3, 4)) |> should.equal(Ok(grid.Push(0, 0)))
  let offline = upgrade(m, 0)
  dict.size(offline.plan.pushes) |> should.equal(0)
  let after = next(m)
  dict.get(after.start.tech.fractions, #(2, 3)) |> should.equal(Ok(5))
}

pub fn the_turn_estimate_includes_automatic_widening_test() {
  let m = network([Node(2, Teal, Point(314, 360), 0)], [Link(0, 2, 1)])
  // A 5.5-energy build would take six turns at the initial throughput.
  let at = Point(684, 610)
  let assert Ok(q) = grid.preview(m, Some(2), at)
  grid.turns(m, q) |> should.equal(5)
  let built = update(m, Release(2, at)) |> next |> next |> next |> next
  grid.online(built, 3) |> should.be_false
  grid.online(next(built), 3) |> should.be_true
}

pub fn only_accumulators_fill_after_commissioning_test() {
  let m = opening()
  grid.next_charge(m) |> should.equal(dict.new())
  let m =
    m |> update(Pick(2)) |> update(Install(grid.Accumulator)) |> next |> next
  grid.stored(m, 2) |> should.equal(0)
  let feed = Link(0, 2, 1)
  let capacity = grid.capacity(m, feed)
  capacity |> should.equal(142)
  grid.next_charge(m) |> should.equal(dict.from_list([#(2, capacity)]))
  let one = next(m)
  grid.stored(one, 2) |> should.equal(capacity)
  grid.available(one, 2) |> should.equal(capacity + grid.capacity(one, feed))
  let full = next(one)
  grid.stored(full, 2) |> should.equal(200)
  grid.available(full, 2) |> should.equal(200 + grid.capacity(full, feed))
  grid.stored(next(full), 2) |> should.equal(200)
  grid.stored(full, 0) |> should.equal(0)
  grid.output(full, Teal) |> should.equal(400)
}

pub fn spare_energy_shares_equally_and_redistributes_at_capacity_test() {
  let m =
    network(
      [
        Node(2, Teal, Point(246, 180), 0),
        Node(3, Teal, Point(360, 360), 0),
        Node(4, Teal, Point(246, 540), 0),
      ],
      [Link(0, 2, 1), Link(0, 3, 4), Link(0, 4, 4)],
    )
  let m = batteries(m, [2, 3, 4])
  let first = update(m, EndTurn)
  grid.stored(first, 2) |> should.equal(100)
  grid.stored(first, 3) |> should.equal(150)
  grid.stored(first, 4) |> should.equal(150)
  grid.available(first, 2)
  |> should.equal(100 + grid.capacity(first, Link(0, 2, 1)))
  let teal = update(first, EndTurn)
  grid.next_charge(teal)
  |> should.equal(dict.from_list([#(2, 200), #(3, 200), #(4, 200)]))
  // Spending 26 dots at the core leaves 14 for three sites.
  let busy = update(m, Release(0, Point(114, 209)))
  grid.next_charge(busy)
  |> should.equal(dict.from_list([#(2, 50), #(3, 50), #(4, 40)]))
}

pub fn charging_cannot_reuse_lanes_or_move_stored_energy_test() {
  let m =
    network(
      [Node(2, Teal, Point(314, 360), 0), Node(3, Teal, Point(514, 360), 0)],
      [Link(0, 2, 1), Link(2, 3, 2)],
    )
  let m = batteries(m, [2, 3])
  let busy = update(m, Release(2, Point(314, 560)))
  remaining(busy) |> should.equal(300)
  grid.next_charge(busy) |> should.equal(dict.from_list([#(2, 0), #(3, 0)]))
  let m = next(m)
  grid.stored(m, 2) |> should.equal(50)
  grid.stored(m, 3) |> should.equal(50)
  let cut = update(m, grid.ToggleLine(0, 2))
  grid.connected(cut) |> should.equal(0)
  grid.available(cut, 2) |> should.equal(100)
  grid.next_charge(cut) |> should.equal(dict.from_list([#(2, 50), #(3, 50)]))
  let assert Ok(q) = grid.preview(cut, Some(2), Point(314, 600))
  grid.turns(cut, q) |> should.equal(0)
  let work = update(cut, Release(2, Point(314, 600)))
  grid.stored(work, 2) |> should.equal(0)
  grid.stored(work, 3) |> should.equal(0)
  remaining(work) |> should.equal(400)
  grid.current(work, Link(2, 3, 2)) |> should.equal(-50)
  next(work).plan.board.projects |> should.equal(work.plan.board.projects)
}

pub fn using_the_core_first_preserves_stored_energy_and_undo_restores_it_test() {
  let m =
    network([Node(2, Teal, Point(300, 360), 0)], [Link(0, 2, 2)])
    |> batteries([2])
    |> next
  grid.stored(m, 2) |> should.equal(200)
  let small = update(m, Release(0, Point(114, 180)))
  remaining(small) |> should.equal(120)
  grid.stored(small, 2) |> should.equal(200)
  let assert Ok(q) = grid.preview(m, Some(2), Point(738, 360))
  grid.turns(m, q) |> should.equal(2)
  let order = update(m, Release(2, Point(738, 360)))
  let capacity = grid.capacity(m, Link(0, 2, 2))
  capacity |> should.equal(209)
  remaining(order) |> should.equal(400 - capacity)
  grid.stored(order, 2) |> should.equal(0)
  grid.current(order, Link(0, 2, 2)) |> should.equal(capacity)
  let assert [job] = order.plan.board.projects
  job.left |> should.equal(540 - capacity - 200)
  let pair = update(order, Release(2, Point(300, 610)))
  list.map(pair.plan.board.projects, grid.assigned(pair, _))
  |> should.equal([209, 200])
  grid.stored(pair, 2) |> should.equal(0)
  update(pair, Undo).plan |> should.equal(order.plan)
  update(order, Undo).plan |> should.equal(m.plan)
  let second = next(order)
  grid.stored(second, 2) |> should.equal(0)
  remaining(second) |> should.equal(400 - job.left)
  let spare = grid.capacity(second, Link(0, 2, 2)) - job.left
  grid.next_charge(second) |> should.equal(dict.from_list([#(2, spare)]))
}

pub fn installation_is_a_load_until_the_junction_reopens_test() {
  let m =
    network(
      [Node(2, Teal, Point(300, 360), 0), Node(3, Teal, Point(500, 360), 0)],
      [Link(0, 2, 4), Link(2, 3, 1)],
    )
  let work = m |> update(Pick(2)) |> update(Install(Shield))
  let assert Ok(bill) = grid.project(work.plan.board, 2, 2)
  grid.dots(bill.total) |> should.equal(20)
  grid.current(work, Link(2, 3, 1)) |> should.equal(0)
  grid.available(work, 3) |> should.equal(0)
  // A paused relay cannot serve work. Its pressure is independent of that load.
  grid.available(next(work), 3) |> should.equal(117)
}

pub fn installations_share_energy_and_respect_undo_test() {
  let m = opening()
  let paying = m |> update(Pick(2)) |> update(Install(Shooter))
  let assert Ok(p) = grid.project(paying.plan.board, 2, 2)
  p.left |> should.equal(200)
  update(paying, Install(Shield)).plan |> should.equal(paying.plan)
  update(paying, Undo).plan |> should.equal(m.plan)
  let sharing =
    m
    |> update(Release(2, Point(386, 451)))
    |> update(Pick(2))
    |> update(Install(Shooter))
  let assert Ok(work) = grid.project(sharing.plan.board, 2, 2)
  work.left |> should.equal(250)
}

pub fn devices_take_power_to_operate_and_cannot_attack_out_of_range_test() {
  let m = network([Node(2, Teal, Point(660, 360), 0)], [Link(0, 2, 4)])
  let s = m |> update(Pick(2)) |> update(Install(Shooter)) |> next
  grid.health(s.start, 1) |> should.equal(60)
  grid.stored(s, 2) |> should.equal(0)
  let fired = next(s)
  grid.health(fired.start, 1) |> should.equal(56)
  grid.stored(fired, 2) |> should.equal(0)
  let win = list.fold(list.range(1, 14), fired, fn(m, _) { next(m) })
  grid.won(win.start) |> should.be_true
  let far =
    opening()
    |> update(Pick(2))
    |> update(Install(Shooter))
    |> next
    |> next
    |> next
    |> next
    |> next
  grid.health(far.start, 1) |> should.equal(grid.core_hp)
  grid.stored(far, 2) |> should.equal(0)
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

pub fn shared_bottlenecks_split_fairly_and_excess_power_reaches_other_sites_test() {
  let m =
    network(
      [Node(2, Teal, Point(256, 360), 0), Node(3, Teal, Point(402, 360), 0)],
      [Link(0, 2, 1), Link(2, 3, 1)],
    )
  let first = update(m, Release(3, Point(530, 300)))
  remaining(first) |> should.equal(300)
  grid.current(first, Link(2, 3, 1)) |> should.equal(100)
  let two = update(first, Release(2, Point(530, 490)))
  list.map(two.plan.board.projects, grid.assigned(two, _))
  |> should.equal([50, 50])
  grid.current(two, Link(2, 3, 1)) |> should.equal(50)
  let three = update(two, Release(0, Point(114, 108)))
  list.map(three.plan.board.projects, grid.assigned(three, _))
  |> should.equal([50, 50, 300])
  remaining(three) |> should.equal(0)
  update(three, Undo).plan |> should.equal(two.plan)
  let later = next(three)
  list.map(later.plan.board.projects, grid.assigned(later, _))
  |> should.equal([63, 60, 60])
  remaining(later) |> should.equal(217)
  let added = update(later, Release(3, Point(530, 130)))
  list.map(added.plan.board.projects, grid.assigned(added, _))
  |> should.equal([43, 40, 60, 40])
  update(added, Undo).plan |> should.equal(later.plan)
}

pub fn small_jobs_return_excess_immediately_in_either_order_test() {
  let m =
    grid.init()
    |> update(Drop(Point(255, 360)))
    |> next
    |> upgrade(0)
    |> next
    |> update(Pick(0))
    |> update(CheckUpgrade(False))
  let short = Release(0, Point(114, 210))
  let long = Release(0, Point(807, 576))
  list.each(
    [update(update(m, short), long), update(update(m, long), short)],
    fn(s) {
      let assert Ok(p) =
        list.find(s.plan.board.projects, fn(p) { p.total == 250 })
      grid.assigned(s, p) |> should.equal(250)
      let assert Ok(q) =
        list.find(s.plan.board.projects, fn(p) { p.total > 550 })
      grid.assigned(s, q) |> should.equal(grid.production(400) - 250)
      remaining(s) |> should.equal(0)
    },
  )
}

pub fn connecting_distant_endpoints_and_preventing_duplicate_orders_test() {
  let m = opening()
  let linking = m |> update(Pick(2)) |> update(BeginLink)
  let distant = update(linking, Pick(1))
  distant.plan |> should.equal(m.plan)
  let third = m |> update(Drop(Point(175, 466))) |> next
  let linked = third |> update(Pick(2)) |> update(BeginLink) |> update(Pick(3))
  remaining(linked) |> should.equal(400 - grid.capacity(third, Link(0, 2, 1)))
  update(linked, Release(2, Point(175, 466))).plan |> should.equal(linked.plan)
  grid.line(next(next(linked)).start, 3, 2) |> should.equal(Ok(Link(2, 3, 1)))
}

pub fn conduits_only_join_friendly_nodes_test() {
  let m = opening()
  update(m, Release(0, Point(846, 360))).plan |> should.equal(m.plan)
  update(m, Release(2, Point(846, 360))).plan |> should.equal(m.plan)
  let illegal =
    network([Node(2, Teal, Point(640, 350), 0)], [Link(0, 2, 4), Link(2, 1, 8)])
  power.available(grid.circuit(illegal.start, Teal), 1) |> should.equal(0)
}

pub fn walls_share_one_budget_and_leave_stored_charge_alone_test() {
  let m =
    network(
      [
        Node(2, Teal, Point(660, 360), 0),
        Node(3, Pink, Point(480, 325), 0),
        Node(4, Teal, Point(660, 244), 0),
      ],
      [Link(0, 2, 2), Link(4, 0, 2), Link(1, 3, 1)],
    )
  let b =
    Board(..m.start, devices: dict.from_list([#(3, grid.Skills(0, 300, 0))]))
  let m = grid.Model(..m, start: b, plan: grid.fresh(b, Teal))
  let m = batteries(m, [2, 4])
  grid.stopped(m, Link(0, 2, 2)) |> should.equal(150)
  grid.current(m, Link(4, 0, 2)) |> should.equal(-50)
  grid.lost_input(m, 4) |> should.equal(150)
  grid.lost_input(m, 0) |> should.equal(0)
  grid.absorbed(m, 3) |> should.equal(300)
  let after = update(m, EndTurn)
  grid.stored(after, 2) |> should.equal(50)
  grid.stored(after, 4) |> should.equal(50)
  grid.span(after.start, 3) |> should.equal(0)
  grid.stored(after, 3) |> should.equal(0)

  let b =
    Board(
      ..b,
      links: [Link(0, 2, 4), Link(1, 3, 1)],
      devices: dict.insert(b.devices, 2, grid.trained(Shooter)),
      tech: grid.Tech(..grid.tech(), priority: dict.from_list([#(2, 1)])),
    )
  let m = grid.Model(..m, start: b, plan: grid.fresh(b, Teal))
  grid.stopped(m, Link(0, 2, 4)) |> should.equal(300)
  grid.feed(m.plan.board, 2) |> should.equal(100)
  let after = update(m, EndTurn)
  grid.health(after.start, 1) |> should.equal(59)
  grid.stored(after, 3) |> should.equal(0)
}

pub fn a_cut_supply_only_loses_new_work_and_undo_restores_the_preview_test() {
  let m =
    network(
      [Node(2, Teal, Point(660, 360), 0), Node(3, Pink, Point(480, 440), 0)],
      [Link(0, 2, 2), Link(1, 3, 1)],
    )
  let b =
    Board(..m.start, devices: dict.from_list([#(3, grid.trained(Shield))]))
  let m = grid.Model(..m, start: b, plan: grid.fresh(b, Teal))
  let work = m |> update(Pick(2)) |> update(Install(Shooter))
  let assert [p] = work.plan.board.projects
  grid.assigned(work, p) |> should.equal(0)
  update(work, Undo).plan |> should.equal(m.plan)
  let after = update(work, EndTurn)
  grid.stored(after, 3) |> should.equal(0)
  dict.get(after.start.debt, 3) |> should.equal(Ok(200))
}

pub fn a_shield_generator_can_be_hit_directly_test() {
  let m =
    network(
      [Node(2, Teal, Point(560, 360), 0), Node(3, Pink, Point(740, 360), 0)],
      [Link(0, 2, 1)],
    )
  let b =
    Board(
      ..m.start,
      devices: dict.from_list([
        #(2, grid.trained(Shooter)),
        #(3, grid.trained(Shield)),
      ]),
      links: [Link(0, 2, 1), Link(1, 3, 2)],
    )
  let m = grid.Model(..m, start: b, plan: grid.fresh(b, Teal))
  let after = update(m, EndTurn)
  grid.health(after.start, 3) |> should.equal(4)
  grid.stored(after, 3) |> should.equal(0)
}

pub fn a_wall_blocks_one_shot_before_the_next_hits_its_target_test() {
  let m =
    network(
      [
        Node(2, Teal, Point(560, 314), 0),
        Node(3, Teal, Point(630, 406), 0),
        Node(4, Pink, Point(740, 360), 0),
        Node(5, Pink, Point(675, 265), 0),
      ],
      [Link(0, 2, 1), Link(0, 3, 1), Link(1, 4, 1)],
    )
  let b =
    Board(
      ..m.start,
      devices: dict.from_list([
        #(2, grid.trained(Shooter)),
        #(3, grid.trained(Shooter)),
        #(5, grid.trained(Shield)),
      ]),
      links: [Link(0, 2, 1), Link(0, 3, 1), Link(1, 4, 1), Link(1, 5, 2)],
      tech: grid.Tech(
        ..grid.tech(),
        priority: dict.from_list([#(2, 4), #(3, 4)]),
        headings: dict.from_list([#(2, 14), #(3, 337)]),
      ),
      damage: dict.from_list([#(4, 3)]),
    )
  let m = grid.Model(..m, start: b, plan: grid.fresh(b, Teal))
  let after = update(m, EndTurn)
  dict.get(after.start.debt, 5) |> should.equal(Ok(375))
  grid.health(after.start, 4) |> should.equal(1)
  let lost = next(after)
  dict.has_key(lost.start.nodes, 4) |> should.be_false
  dict.has_key(lost.start.charge, 4) |> should.be_false
  dict.has_key(lost.start.tech.priority, 2) |> should.be_false
  dict.has_key(lost.start.tech.aim, 3) |> should.be_false
  grid.line(lost.start, 1, 4) |> should.equal(Error(Nil))
  dict.has_key(lost.start.devices, 4) |> should.be_false
}

pub fn upgrading_the_core_keeps_capacitors_live_test() {
  let m = network([Node(2, Teal, Point(660, 360), 0)], [Link(0, 2, 2)])
  let b =
    Board(
      ..m.start,
      nodes: dict.insert(m.start.nodes, 3, Node(3, Teal, Point(510, 360), 0)),
      links: [Link(0, 2, 2), Link(2, 3, 2)],
      devices: dict.from_list([
        #(2, grid.trained(Shooter)),
        #(3, grid.trained(grid.Accumulator)),
      ]),
      charge: dict.from_list([#(3, 200)]),
    )
  let m = grid.Model(..m, start: b, plan: grid.fresh(b, Teal))
  let dark = m |> upgrade(0) |> update(EndTurn)
  grid.stored(dark, 2) |> should.equal(0)
  grid.health(dark.start, 1) |> should.equal(58)
}

pub fn active_devices_and_construction_share_a_bottleneck_test() {
  let m = network([Node(2, Teal, Point(660, 360), 0)], [Link(0, 2, 2)])
  let b =
    Board(..m.start, devices: dict.from_list([#(2, grid.trained(Shooter))]))
  let m = grid.Model(..m, start: b, plan: grid.fresh(b, Teal))
  grid.feed(m.plan.board, 2) |> should.equal(200)
  let work = update(m, Release(2, Point(460, 110)))
  grid.feed(work.plan.board, 2) |> should.equal(100)
  let assert [p] = work.plan.board.projects
  grid.assigned(work, p) |> should.equal(100)
  update(work, Undo).plan |> should.equal(m.plan)
  let spent = update(work, EndTurn)
  grid.health(spent.start, 1) |> should.equal(59)
  grid.stored(spent, 2) |> should.equal(0)
}

pub fn shields_can_block_during_a_core_upgrade_test() {
  let m =
    network(
      [Node(2, Teal, Point(194, 448), 0), Node(3, Pink, Point(310, 360), 0)],
      [Link(0, 2, 1), Link(1, 3, 1)],
    )
  let b =
    Board(
      ..m.start,
      nodes: dict.insert(m.start.nodes, 4, Node(4, Teal, Point(194, 558), 0)),
      links: [Link(0, 2, 1), Link(1, 3, 1), Link(2, 4, 2)],
      devices: dict.from_list([
        #(2, grid.trained(Shield)),
        #(3, grid.trained(Shooter)),
        #(4, grid.trained(grid.Accumulator)),
      ]),
      charge: dict.from_list([#(4, 125)]),
      tech: grid.Tech(..grid.tech(), priority: dict.from_list([#(3, 0)])),
    )
  let m = grid.Model(..m, start: b, plan: grid.fresh(b, Teal))
  let after = next(upgrade(m, 0))
  grid.health(after.start, 0) |> should.equal(60)
  grid.stored(after, 2) |> should.equal(0)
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
      Node(3, Pink, Point(420, 156), 0),
      Node(4, Pink, Point(420, 558), 0),
    ],
    [Link(0, 2, 1), Link(3, 4, 1), Link(1, 3, 4)],
  )
}

pub fn opposing_currents_cancel_and_switches_are_reversible_test() {
  let m = batteries(crossed(), [2, 3, 4])
  let t = Link(0, 2, 1)
  let p = Link(3, 4, 1)
  m.plan.supply.crossings
  |> should.equal([grid.Crossing(Point(420, 360), t, p, True)])
  grid.capacity(m, t) |> should.equal(0)
  grid.available(m, 2) |> should.equal(0)
  grid.available(m, 3) |> should.equal(300)
  remaining(m) |> should.equal(300)
  let selected = update(m, grid.InspectClash(0))
  update(selected, grid.ToggleLine(3, 4)).plan |> should.equal(m.plan)
  let open = update(selected, grid.ToggleLine(2, 0))
  remaining(open) |> should.equal(400)
  grid.available(open, 2) |> should.equal(0)
  grid.available(open, 4) |> should.equal(100)
  update(open, Undo).plan |> should.equal(m.plan)
  let resumed = next(open)
  grid.paused(resumed.start, t) |> should.be_true
  let on = update(resumed, grid.ToggleLine(0, 2))
  on.plan.supply.crossings |> should.equal(m.plan.supply.crossings)
  grid.capacity(on, p) |> should.equal(grid.width_of(resumed.start, p) - 100)
  on.plan.net |> should.equal(m.plan.net)
  grid.stored(on, 2) |> should.equal(0)
  grid.stored(on, 3) |> should.equal(200)
  grid.stored(on, 4) |> should.equal(100)
  let spent = update(resumed, Release(0, Point(114, 500)))
  update(spent, grid.ToggleLine(2, 0)).plan |> should.equal(spent.plan)
}

pub fn a_switch_can_release_the_last_unit_of_a_blockaded_core_test() {
  let m =
    network(
      [
        Node(2, Teal, Point(732, 360), 0),
        Node(3, Pink, Point(243, 156), 0),
        Node(4, Pink, Point(243, 558), 0),
        Node(5, Pink, Point(373, 156), 0),
        Node(6, Pink, Point(373, 558), 0),
        Node(7, Pink, Point(503, 156), 0),
        Node(8, Pink, Point(503, 558), 0),
        Node(9, Pink, Point(633, 156), 0),
        Node(10, Pink, Point(633, 558), 0),
      ],
      [
        Link(0, 2, 4),
        Link(3, 4, 1),
        Link(5, 6, 1),
        Link(7, 8, 1),
        Link(9, 10, 1),
        Link(1, 9, 4),
        Link(9, 7, 4),
        Link(7, 5, 4),
        Link(5, 3, 4),
      ],
    )
  remaining(m) |> should.equal(0)
  remaining(update(m, grid.ToggleLine(0, 2))) |> should.equal(400)
}

pub fn crossing_cannot_spend_the_same_lane_twice_or_draw_from_a_dead_line_test() {
  let t = Link(0, 2, 2)
  let m =
    network(
      [
        Node(2, Teal, Point(742, 360), 0),
        Node(3, Pink, Point(304, 85), 0),
        Node(4, Pink, Point(304, 500), 0),
        Node(5, Pink, Point(530, 85), 0),
        Node(6, Pink, Point(530, 500), 0),
        Node(7, Teal, Point(180, 555), 0),
        Node(8, Teal, Point(180, 205), 0),
      ],
      [t, Link(3, 4, 1), Link(5, 6, 1), Link(7, 8, 1), Link(1, 3, 4)],
    )
  // Second opposing line is dead. Third intersection is friendly.
  list.length(m.plan.supply.crossings) |> should.equal(2)
  list.filter(m.plan.supply.crossings, fn(c) { c.live })
  |> list.length
  |> should.equal(1)
  grid.capacity(m, t) |> should.equal(100)
  grid.available(m, 0) |> should.equal(300)
  grid.available(m, 2) |> should.equal(100)
  grid.current(m, t) |> should.equal(0)
  let paid = update(m, Release(2, Point(681, 210)))
  grid.current(paid, t) |> should.equal(100)
  grid.available(paid, 2) |> should.equal(0)
  grid.available(paid, 0) |> should.equal(200)
  grid.available(paid, 3) |> should.equal(300)
  update(paid, Undo).plan |> should.equal(m.plan)
  let dark = upgrade(m, 0)
  remaining(dark) |> should.equal(0)
  grid.available(dark, 3) |> should.equal(400)
  grid.current(dark, Link(1, 3, 4)) |> should.equal(0)
  grid.current(m, Link(1, 3, 4)) |> should.equal(100)
  let m =
    network(
      [
        Node(2, Teal, Point(710, 360), 0),
        Node(3, Pink, Point(380, 122), 0),
        Node(4, Pink, Point(380, 520), 0),
        Node(5, Pink, Point(530, 122), 0),
        Node(6, Pink, Point(530, 520), 0),
      ],
      [
        Link(0, 2, 1),
        Link(3, 4, 1),
        Link(5, 6, 1),
        Link(1, 5, 4),
        Link(5, 3, 4),
      ],
    )
  remaining(m) |> should.equal(300)
  power.remaining(m.plan.supply.pink) |> should.equal(300)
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
      [Node(2, Pink, Point(420, 140), 0), Node(3, Pink, Point(420, 570), 0)],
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
        Node(2, Teal, Point(395, 330), 0),
        Node(3, Pink, Point(625, 330), 0),
        Node(4, Pink, Point(675, 560), 0),
      ],
      [Link(0, 2, 1), Link(2, 3, 2), Link(1, 3, 4), Link(4, 3, 2)],
    )
  let m = update(m, Release(0, Point(114, 190)))
  let d = grid.delivery(m, 2)
  d.amount |> should.equal(100)
  remaining(m) |> should.equal(130)
  grid.available(m, 3) |> should.equal(400)
  grid.bottleneck(m, d, Link(0, 2, 1)) |> should.be_true
  let selected = m |> update(Pick(3))
  selected.plan |> should.equal(m.plan)
  selected.selected |> should.equal(grid.Focus(3))
}
