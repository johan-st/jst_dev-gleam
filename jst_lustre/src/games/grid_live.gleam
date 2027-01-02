//// WebSocket snapshots are authoritative. Only selection, drag previews
//// and status messages are updated locally during a live match.

import games/grid
import gleam/dict
import gleam/dynamic/decode
import gleam/int
import gleam/json
import gleam/list
import gleam/option.{type Option, None, Some}
import gleam/set
import lustre/effect.{type Effect}

pub type Phase {
  Menu
  Local
  Opening
  Live
}

pub type Model {
  Model(
    phase: Phase,
    game: grid.Model,
    frame: Frame,
    role: Int,
    seq: Int,
    join: String,
    watch: String,
    invite: String,
    copied: String,
    notice: String,
    online: Bool,
    generation: Int,
    drop: Option(grid.Point),
  )
}

pub type Frame {
  Frame(
    tick: Int,
    winner: Int,
    ready: Bool,
    computer: Bool,
    round: Int,
    last: Int,
    requested: Bool,
  )
}

pub type Msg {
  Action(grid.Msg)
  Start(String)
  LocalGame
  Exit
  PlayAgain
  Resign
  Copy(String)
  Copied(Int, String)
  Snapshot(Int, String, Int, String, String)
  Status(Int, String, String)
}

@external(javascript, "./grid_live.ffi.mjs", "entry")
fn entry() -> String

@external(javascript, "./grid_live.ffi.mjs", "connect")
fn connect(
  mode: String,
  receive: fn(String, Int, String, String) -> Nil,
  status: fn(String, String) -> Nil,
) -> Nil

@external(javascript, "./grid_live.ffi.mjs", "close")
fn close(clear: Bool) -> Nil

@external(javascript, "./grid_live.ffi.mjs", "send")
fn send(order: json.Json) -> Nil

@external(javascript, "./grid_live.ffi.mjs", "copy")
fn copy_link(link: String, callback: fn(String) -> Nil) -> Nil

/// No connection is opened until a player starts or resumes a room.
pub fn init() -> Model {
  Model(
    Menu,
    grid.init(),
    Frame(0, -1, False, False, 1, 0, False),
    0,
    0,
    "",
    "",
    "",
    "",
    "",
    False,
    0,
    None,
  )
}

/// Return to the game after navigation, preserving local two-player play.
pub fn enter(m: Model) -> #(Model, Effect(Msg)) {
  case entry(), m.phase {
    "join", _ -> #(Model(..m, phase: Menu, invite: "join"), effect.none())
    "watch", _ -> #(Model(..m, phase: Menu, invite: "watch"), effect.none())
    "resume", _ -> update(m, Start("resume"))
    _, _ -> #(m, effect.none())
  }
}

/// Retire the socket before clearing room data on navigation or sign-out.
pub fn leave(m: Model, clear: Bool) -> #(Model, Effect(Msg)) {
  case m.phase {
    Local if m.game.menu_open -> update(m, Action(grid.ToggleMenu))
    Local -> #(m, effect.none())
    _ -> #(
      Model(..init(), generation: m.generation + 1),
      effect.from(fn(_) { close(clear) }),
    )
  }
}

/// Teal and Pink use the same commands and panel. Spectators see Teal's view.
pub fn seat(role: Int) -> grid.Side {
  case role {
    1 -> grid.Pink
    _ -> grid.Teal
  }
}

/// Select a per-player value from a server frame.
pub fn value(items: List(Int), role: Int) -> Int {
  case items, role {
    [_, b, ..], 1 -> b
    [a, ..], _ -> a
    _, _ -> 0
  }
}

fn flag(items: List(Bool), role: Int) -> Bool {
  case items, role {
    [_, b, ..], 1 -> b
    [a, ..], _ -> a
    _, _ -> False
  }
}

type Site {
  Site(
    node: grid.Node,
    charge: Int,
    funding: String,
    skills: grid.Skills,
    build: Int,
    damage: Int,
    feed: Int,
    absorbed: Int,
    mode: Bool,
    priority: Int,
    heading: Int,
    work: Int,
    powered: Bool,
    goal: Int,
  )
}

fn node_decoder() {
  use id <- decode.field("ID", decode.int)
  use side <- decode.field("Side", decode.int)
  use x <- decode.field("X", decode.int)
  use y <- decode.field("Y", decode.int)
  use invest <- decode.field("Invest", decode.int)
  use mode <- decode.field("Mode", decode.bool)
  use priority <- decode.field("Priority", decode.int)
  use heading <- decode.field("Heading", decode.int)
  use work <- decode.field("Work", decode.int)
  use goal <- decode.field("Goal", decode.int)
  use powered <- decode.field("Powered", decode.bool)
  use charge <- decode.field("Charge", decode.int)
  use funding <- decode.field("Funding", decode.string)
  use attack <- decode.field("Attack", decode.int)
  use barrier <- decode.field("Barrier", decode.int)
  use bank <- decode.field("Bank", decode.int)
  use build <- decode.field("Build", decode.int)
  use damage <- decode.field("Damage", decode.int)
  use intake <- decode.field("Intake", decode.list(decode.int))
  use absorbed <- decode.field("Absorbed", decode.int)
  decode.success(Site(
    grid.Node(id, seat(side), grid.Point(x, y), invest),
    charge,
    funding,
    grid.Skills(attack, barrier, bank),
    build,
    damage,
    int.sum(intake),
    absorbed,
    mode,
    priority,
    heading,
    work,
    powered,
    goal,
  ))
}

fn line_decoder() {
  use a <- decode.field("A", decode.int)
  use b <- decode.field("B", decode.int)
  use invest <- decode.field("Invest", decode.int)
  use mode <- decode.field("Mode", decode.bool)
  use boost <- decode.field("Boost", decode.int)
  use quote <- decode.optional_field("BoostCost", 0, decode.int)
  use rating <- decode.field("Rating", decode.int)
  use flow <- decode.field("Flow", decode.int)
  use stopped <- decode.field("Stopped", decode.int)
  use used <- decode.field("Used", decode.int)
  use off <- decode.field("Off", decode.bool)
  use from <- decode.field("From", decode.int)
  use cost <- decode.field("Cost", decode.int)
  use left <- decode.field("Left", decode.int)
  use junction <- decode.field("Junction", decode.bool)
  let to = case from == a {
    True -> b
    False -> a
  }
  decode.success(#(
    grid.Link(a, b, rating),
    off,
    flow,
    grid.Project(from, to, cost, left, junction),
    stopped,
    used,
    invest,
    mode,
    boost,
    quote,
  ))
}

fn decoder(role: Int) {
  use ms <- decode.field("StepMillis", decode.int)
  use ticks <- decode.field("CycleTicks", decode.int)
  use tick <- decode.field("Tick", decode.int)
  use winner <- decode.field("Winner", decode.int)
  use ready <- decode.field("Ready", decode.bool)
  use computer <- decode.field("Computer", decode.bool)
  use round <- decode.field("Round", decode.int)
  use last <- decode.field("Last", decode.list(decode.int))
  use requested <- decode.field("Rematch", decode.list(decode.bool))
  use devices <- decode.field("Nodes", decode.list(node_decoder()))
  use wires <- decode.field("Lines", decode.list(line_decoder()))
  use available <- decode.field("Available", decode.list(decode.int))
  let nodes = list.map(devices, fn(d) { d.node })
  let ids = list.map(nodes, fn(n) { n.id })
  let charges =
    list.map(devices, fn(d) { #(d.node.id, d.charge) }) |> dict.from_list
  let damage =
    list.map(devices, fn(d) { #(d.node.id, d.damage) }) |> dict.from_list
  // Intake records the last ten ticks. Show it in the same units as line flow.
  let feed =
    list.map(devices, fn(d) { #(d.node.id, d.feed * ticks / 10) })
    |> dict.from_list
  let installed =
    devices
    |> list.filter(fn(d) { d.skills != grid.empty_skills() })
    |> list.map(fn(d) { #(d.node.id, d.skills) })
    |> dict.from_list
  let funding =
    list.filter_map(devices, fn(d) {
      case d.funding {
        "shooter" -> Ok(#(d.node.id, grid.Shooter))
        "shield" -> Ok(#(d.node.id, grid.Shield))
        "accumulator" -> Ok(#(d.node.id, grid.Accumulator))
        _ -> Error(Nil)
      }
    })
    |> dict.from_list
  let installations =
    list.filter_map(devices, fn(d) {
      case dict.get(funding, d.node.id) {
        Ok(kind) if d.build > 0 ->
          Ok(grid.Project(
            d.node.id,
            d.node.id,
            grid.device_cost(kind),
            d.build,
            False,
          ))
        _ -> Error(Nil)
      }
    })
  // The shared field resolves crossings oldest first from a newest-first list.
  let links = list.map(wires, fn(w) { w.0 }) |> list.reverse
  let paused =
    list.filter_map(wires, fn(w) {
      case w.1 {
        True -> Ok(#({ w.0 }.a, { w.0 }.b))
        False -> Error(Nil)
      }
    })
    |> set.from_list
  let projects =
    list.filter_map(wires, fn(w) {
      case { w.3 }.left > 0 {
        True -> Ok(w.3)
        False -> Error(Nil)
      }
    })
  let flows =
    list.map(wires, fn(w) { #(#({ w.0 }.a, { w.0 }.b), w.2) }) |> dict.from_list
  let stopped =
    list.map(wires, fn(w) { #(#({ w.0 }.a, { w.0 }.b), w.4) }) |> dict.from_list
  let nodes_in_mode = list.filter(devices, fn(d) { d.mode })
  let down =
    nodes_in_mode
    |> list.filter(fn(d) { grid.core(d.node.id) })
    |> list.map(fn(d) { d.node.owner })
    |> set.from_list
  let modes =
    list.append(
      list.map(nodes_in_mode, fn(d) { #(d.node.id, d.node.id) }),
      wires
        |> list.filter(fn(w) { w.7 })
        |> list.map(fn(w) { grid.key({ w.0 }.a, { w.0 }.b) }),
    )
    |> set.from_list
  let fractions =
    list.map(wires, fn(w) { #(grid.key({ w.0 }.a, { w.0 }.b), w.6) })
    |> dict.from_list
  let priority =
    devices
    |> list.filter(fn(d) { d.priority > 0 })
    |> list.map(fn(d) { #(d.node.id, d.priority - 1) })
    |> dict.from_list
  let headings =
    list.map(devices, fn(d) { #(d.node.id, d.heading) }) |> dict.from_list
  let work = list.map(devices, fn(d) { #(d.node.id, d.work) }) |> dict.from_list
  let powered =
    devices
    |> list.filter(fn(d) { d.powered })
    |> list.map(fn(d) { d.node.id })
    |> set.from_list
  let tech =
    grid.Tech(
      ..grid.tech(),
      modes:,
      fractions:,
      priority:,
      headings:,
      work:,
      powered:,
      funding:,
    )
  let board =
    grid.Board(
      dict.from_list(list.zip(ids, nodes)),
      links,
      list.append(projects, installations),
      paused,
      down,
      charges,
      installed,
      damage,
      feed,
      dict.new(),
      tech,
    )
  let values = dict.from_list(list.zip(ids, available))
  let locked = !ready || winner != -1 || role == 2
  let absorbed =
    list.map(devices, fn(d) { #(d.node.id, d.absorbed) }) |> dict.from_list
  let slots =
    list.map(wires, fn(w) { #(#({ w.0 }.a, { w.0 }.b), w.5) }) |> dict.from_list
  let boosts =
    list.append(
      devices
        |> list.filter(fn(d) { d.goal > 0 })
        |> list.map(fn(d) { #(grid.key(d.node.id, d.node.id), d.goal) }),
      wires
        |> list.filter(fn(w) { w.8 > 0 })
        |> list.map(fn(w) { #(grid.key({ w.0 }.a, { w.0 }.b), w.8) }),
    )
    |> dict.from_list
  let boost_prices =
    wires
    |> list.filter(fn(w) { w.9 > 0 })
    |> list.map(fn(w) { #(grid.key({ w.0 }.a, { w.0 }.b), w.9) })
    |> dict.from_list
  let data =
    grid.Telemetry(
      values,
      flows,
      slots,
      stopped,
      absorbed,
      ms * ticks / 1000,
      boosts,
      boost_prices,
      locked,
    )
  let frame =
    Frame(
      tick,
      winner,
      ready,
      computer,
      round,
      value(last, role),
      flag(requested, role),
    )
  decode.success(#(frame, board, data))
}

fn request(
  m: Model,
  action: String,
  from: Int,
  to: Int,
  x: Int,
  y: Int,
) -> #(Model, Effect(Msg)) {
  case !m.online || m.role == 2 || !m.frame.ready {
    True -> #(m, effect.none())
    False -> {
      let seq = m.seq + 1
      let order =
        json.object([
          #("action", json.string(action)),
          #("from", json.int(from)),
          #("to", json.int(to)),
          #("x", json.int(x)),
          #("y", json.int(y)),
          #("seq", json.int(seq)),
          #("round", json.int(m.frame.round)),
        ])
      #(Model(..m, seq:, notice: ""), effect.from(fn(_) { send(order) }))
    }
  }
}

fn build(m: Model, proposal: Result(grid.Proposal, String)) {
  let m = Model(..m, game: grid.update(m.game, grid.Cancel))
  case proposal {
    Error(reason) -> #(Model(..m, notice: reason), effect.none())
    Ok(q) ->
      request(
        Model(..m, drop: case q.junction {
          True -> Some(q.at)
          False -> None
        }),
        "build",
        q.from,
        case q.junction {
          True -> -1
          False -> q.to
        },
        q.at.x,
        q.at.y,
      )
  }
}

// The opponent can add a site during a drag. Wait for the accepted order
// and match its coordinates instead of predicting the next server ID.
fn focus_drop(game: grid.Model, drop: Option(grid.Point)) -> grid.Model {
  case drop {
    None -> game
    Some(at) -> {
      let b = game.plan.board
      case
        dict.values(b.nodes)
        |> list.find(fn(n) {
          n.at == at && n.owner == grid.active(game) && !grid.core(n.id)
        })
      {
        Ok(n) ->
          grid.Model(..game, selected: grid.Focus(n.id), panel: grid.Default)
        Error(_) -> game
      }
    }
  }
}

fn act(m: Model, msg: grid.Msg) {
  let g = m.game
  let m = Model(..m, notice: "", copied: "", drop: None)
  case msg, g.selected {
    grid.Release(id, at), _ -> build(m, grid.preview(g, Some(id), at))
    grid.Drop(at), _ | grid.Tray, grid.Aim(at) ->
      build(m, grid.preview(g, None, at))
    grid.Pick(to), grid.Linking(from) ->
      request(
        Model(..m, game: grid.update(g, grid.Cancel)),
        "build",
        from,
        to,
        0,
        0,
      )
    grid.Pick(to), grid.Focus(from) if g.panel == grid.Targeting ->
      case grid.mark(g, from, to) {
        Some(target) ->
          request(
            Model(..m, game: grid.update(g, grid.Show(grid.Default))),
            "target",
            from,
            target,
            0,
            0,
          )
        None -> #(Model(..m, game: grid.update(g, msg)), effect.none())
      }
    grid.Boost, grid.Focus(id) ->
      request(
        Model(..m, game: grid.update(g, grid.Cancel)),
        "boost",
        id,
        id,
        0,
        0,
      )
    grid.Boost, grid.Wire(a, b) ->
      request(
        Model(..m, game: grid.update(g, grid.Cancel)),
        "boost",
        a,
        b,
        0,
        0,
      )
    grid.CheckUpgrade(on), grid.Focus(id) ->
      request(
        Model(..m, game: grid.update(g, grid.Show(grid.Default))),
        case on {
          True -> "upgrade"
          False -> "resume"
        },
        id,
        0,
        0,
        0,
      )
    grid.Destroy, grid.Focus(id) if g.panel == grid.ConfirmDestroy ->
      request(
        Model(..m, game: grid.update(g, grid.Cancel)),
        "destroy",
        id,
        0,
        0,
        0,
      )
    grid.ToggleLine(a, b), _ -> request(m, "switch", a, b, 0, 0)
    grid.StopFunding, grid.Focus(id) -> request(m, "stop", id, id, 0, 0)
    grid.Install(kind), grid.Focus(id) ->
      request(
        m,
        case kind {
          grid.Accumulator -> "accumulator"
          grid.Shooter -> "shooter"
          grid.Shield -> "shield"
        },
        id,
        0,
        0,
        0,
      )
    grid.Upgrade, grid.Wire(a, b) ->
      request(
        m,
        case grid.upgrading(g.plan.board, a, b) {
          True -> "reopen"
          False -> "widen"
        },
        a,
        b,
        0,
        0,
      )
    grid.EndTurn, _ | grid.Undo, _ | grid.Restart, _ | grid.Upgrade, _ -> #(
      m,
      effect.none(),
    )
    _, _ -> #(Model(..m, game: grid.update(g, msg)), effect.none())
  }
}

@external(javascript, "./grid.ffi.mjs", "afterHold")
fn after_hold(callback: fn() -> Nil) -> Nil

fn with_press(m: Model, press: Option(grid.Press)) -> Model {
  Model(..m, game: grid.Model(..m.game, press:))
}

fn issue(m: Model, msg: grid.Msg) -> #(Model, Effect(Msg)) {
  case m.phase {
    Local -> #(Model(..m, game: grid.update(m.game, msg)), effect.none())
    Live -> act(m, msg)
    _ -> #(m, effect.none())
  }
}

fn direct(m: Model, p: grid.Press, command: String) -> #(Model, Effect(Msg)) {
  let next = grid.Press(..p, command:, renewed: m.frame.tick)
  let m = with_press(m, Some(next))
  case m.phase, command == p.command {
    Live, False -> {
      let action = case command {
        "" -> "release"
        _ -> command
      }
      request(m, action, p.a, p.b, 0, 0)
    }
    _, _ -> #(m, effect.none())
  }
}

fn start_hold(m: Model, p: grid.Press) {
  let g = m.game
  let b = g.plan.board
  let own = grid.node(b, p.a).owner == grid.active(g)
  let free = case p.a == p.b {
    True -> grid.online(g, p.a)
    False ->
      case grid.line(b, p.a, p.b) {
        Ok(l) -> l.rating > 0 && !grid.upgrading(b, p.a, p.b)
        Error(_) -> False
      }
  }
  case
    own
    && free
    && !g.menu_open
    && { m.phase == Local || m.online && m.role != 2 }
  {
    False -> #(m, effect.none())
    True -> {
      let selected = case p.a == p.b {
        True -> grid.Focus(p.a)
        False -> grid.Wire(p.a, p.b)
      }
      let game = grid.Model(..g, selected:, panel: grid.Default, feedback: "")
      let cmd = case p.a == p.b, grid.core(p.a) {
        False, _ -> "hold_line"
        True, True -> "hold_core"
        _, _ -> ""
      }
      direct(
        Model(..m, game:, notice: "", drop: None),
        grid.Press(..p, held: True),
        cmd,
      )
    }
  }
}

fn finish_press(m: Model, p: grid.Press, cancelled: Bool, at: grid.Point) {
  let m = with_press(m, None)
  case p.held, p.dragging, cancelled, m.phase {
    True, _, _, Live if p.command != "" -> request(m, "release", p.a, p.b, 0, 0)
    True, _, False, Local ->
      case p.command {
        "hold_attack" -> issue(m, grid.Install(grid.Shooter))
        "hold_shield" -> issue(m, grid.Install(grid.Shield))
        "hold_storage" -> issue(m, grid.Install(grid.Accumulator))
        "hold_core" -> issue(m, grid.CheckUpgrade(True))
        "hold_line" -> issue(m, grid.Upgrade)
        _ -> #(m, effect.none())
      }
    True, _, _, _ -> #(m, effect.none())
    _, _, True, _ -> issue(m, grid.Cancel)
    _, True, _, _ if at.x == -1 && at.y == -1 -> issue(m, grid.Cancel)
    _, True, _, _ -> issue(m, grid.Release(p.a, at))
    _, _, _, _ if p.a == p.b -> issue(m, grid.Pick(p.a))
    _, _, _, _ -> issue(m, grid.PickLink(p.a, p.b))
  }
}

fn gesture(m: Model, msg: grid.Msg) -> #(Model, Effect(Msg)) {
  case msg, m.game.press {
    grid.Pressed(p), None -> #(
      with_press(m, Some(p)),
      effect.from(fn(dispatch) {
        after_hold(fn() { dispatch(Action(grid.Dwell(p.token))) })
      }),
    )
    grid.Dwell(token), Some(p) if p.token == token && !p.dragging ->
      start_hold(m, p)
    grid.Motion(id, _, _, _, zone), Some(p)
      if id == p.id && p.held && p.a == p.b && p.a >= 2
    -> {
      case zone == p.command {
        True -> #(m, effect.none())
        False -> direct(m, p, zone)
      }
    }
    grid.Motion(id, x, y, at, _), Some(p)
      if id == p.id && !p.held && p.a == p.b
    -> {
      let moved =
        p.dragging
        || int.absolute_value(x - p.x) > 9
        || int.absolute_value(y - p.y) > 9
      case moved && grid.online(m.game, p.a) {
        True -> {
          let m = with_press(m, Some(grid.Press(..p, dragging: True)))
          case at.x == -1 && at.y == -1 {
            True -> issue(m, grid.Cancel)
            False -> issue(m, grid.Stretch(p.a, at))
          }
        }
        False -> #(m, effect.none())
      }
    }
    grid.Lift(id, at), Some(p) if p.id == id -> finish_press(m, p, False, at)
    grid.Lost(id), Some(p) if p.id == id ->
      finish_press(m, p, True, grid.Point(0, 0))
    grid.Pressed(_), _
    | grid.Motion(..), _
    | grid.Lift(..), _
    | grid.Lost(_), _
    | grid.Dwell(_), _
    -> #(m, effect.none())
    _, Some(p) if p.held -> #(m, effect.none())
    _, _ -> issue(m, msg)
  }
}

// Renew only while the matching pointer is down and snapshots are live.
// The simulation expires the request by itself after a lost connection.
fn renew(m: Model) -> #(Model, Effect(Msg)) {
  case m.game.press {
    Some(p) if p.held && p.command != "" && m.frame.tick - p.renewed >= 4 -> {
      let m = with_press(m, Some(grid.Press(..p, renewed: m.frame.tick)))
      request(m, p.command, p.a, p.b, 0, 0)
    }
    _ -> #(m, effect.none())
  }
}

/// Apply only authenticated snapshots from the current socket generation.
pub fn update(m: Model, msg: Msg) -> #(Model, Effect(Msg)) {
  case msg {
    LocalGame -> #(
      Model(..m, phase: Local, game: grid.init()),
      effect.from(fn(_) { close(True) }),
    )
    Exit -> #(
      Model(..init(), generation: m.generation + 1),
      effect.from(fn(_) { close(True) }),
    )
    Start(mode) -> {
      let gen = m.generation + 1
      let next = Model(..init(), phase: Opening, generation: gen)
      let fx =
        effect.from(fn(dispatch) {
          connect(
            mode,
            fn(raw, role, join, watch) {
              dispatch(Snapshot(gen, raw, role, join, watch))
            },
            fn(kind, note) { dispatch(Status(gen, kind, note)) },
          )
        })
      #(next, fx)
    }
    Status(gen, _, _) | Snapshot(gen, _, _, _, _) | Copied(gen, _)
      if gen != m.generation
    -> #(m, effect.none())
    Status(_, "fatal", note) -> #(
      Model(..init(), notice: note, generation: m.generation + 1),
      effect.from(fn(_) { close(True) }),
    )
    Status(_, "retry", note) -> #(
      with_press(Model(..m, online: False, notice: note, drop: None), None),
      effect.none(),
    )
    Status(_, _, note) -> #(Model(..m, notice: note, drop: None), effect.none())
    Snapshot(_, raw, role, join, watch) ->
      case json.parse(raw, decoder(role)) {
        Error(_) ->
          update(
            m,
            Status(m.generation, "fatal", "Could not read the Grid match."),
          )
        Ok(#(frame, board, data)) -> {
          let reset = frame.round != m.frame.round || m.phase != Live
          let game = case reset {
            True -> grid.init()
            False -> m.game
          }
          let seq = case reset || !m.online {
            True -> frame.last
            False -> int.max(m.seq, frame.last)
          }
          let notice = case !m.online || reset {
            True -> ""
            False -> m.notice
          }
          let game = grid.observe(game, board, seat(role), data)
          let #(game, drop) = case reset || frame.last >= m.seq {
            True if reset -> #(game, None)
            True -> #(focus_drop(game, m.drop), None)
            False -> #(game, m.drop)
          }
          renew(
            Model(
              ..m,
              phase: Live,
              online: True,
              game:,
              drop:,
              frame:,
              role:,
              seq:,
              join:,
              watch:,
              notice:,
            ),
          )
        }
      }
    Copy(link) -> #(
      m,
      effect.from(fn(dispatch) {
        copy_link(link, fn(result) { dispatch(Copied(m.generation, result)) })
      }),
    )
    Copied(_, link) -> #(Model(..m, copied: link), effect.none())
    Action(grid.ToggleRules) -> #(
      Model(..m, game: grid.update(m.game, grid.ToggleRules)),
      effect.none(),
    )
    Action(action) -> gesture(m, action)
    PlayAgain -> request(m, "rematch", m.role, 0, 0, 0)
    Resign ->
      request(
        Model(..m, game: grid.update(m.game, grid.ConfirmRestart(False))),
        "resign",
        m.role,
        0,
        0,
        0,
      )
  }
}
