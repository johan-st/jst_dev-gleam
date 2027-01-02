//// WebSocket snapshots are authoritative. Only selection, drag previews
//// and status messages are updated locally during a live match.

import games/grid
import gleam/dict.{type Dict}
import gleam/dynamic/decode
import gleam/int
import gleam/json
import gleam/list
import gleam/option.{None, Some}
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
    offline: List(Int),
    hits: List(Int),
    targets: List(Int),
    connected: Int,
    reach: Dict(Int, Int),
    requested: Bool,
  )
}

pub type Msg {
  Action(grid.Msg)
  Widen(Int, Int)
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
    Frame(
      0,
      -1,
      False,
      False,
      1,
      0,
      [0, 0],
      [0, 0],
      [-1, -1],
      0,
      dict.new(),
      False,
    ),
    0,
    0,
    "",
    "",
    "",
    "",
    "",
    False,
    0,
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

fn node_decoder() {
  use id <- decode.field("ID", decode.int)
  use side <- decode.field("Side", decode.int)
  use x <- decode.field("X", decode.int)
  use y <- decode.field("Y", decode.int)
  use level <- decode.field("Level", decode.int)
  use charge <- decode.field("Charge", decode.int)
  decode.success(#(grid.Node(id, seat(side), grid.Point(x, y), level), charge))
}

fn line_decoder() {
  use a <- decode.field("A", decode.int)
  use b <- decode.field("B", decode.int)
  use rating <- decode.field("Rating", decode.int)
  use flow <- decode.field("Flow", decode.int)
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
  ))
}

fn pulse_decoder() {
  use hit <- decode.field("Hit", decode.int)
  use to <- decode.field("To", decode.int)
  decode.success(#(hit, to))
}

fn decoder(role: Int) {
  use tick <- decode.field("Tick", decode.int)
  use winner <- decode.field("Winner", decode.int)
  use ready <- decode.field("Ready", decode.bool)
  use computer <- decode.field("Computer", decode.bool)
  use round <- decode.field("Round", decode.int)
  use last <- decode.field("Last", decode.list(decode.int))
  use requested <- decode.field("Rematch", decode.list(decode.bool))
  use devices <- decode.field("Nodes", decode.list(node_decoder()))
  use wires <- decode.field("Lines", decode.list(line_decoder()))
  use offline <- decode.field("Offline", decode.list(decode.int))
  use pulses <- decode.field("Pulses", decode.list(pulse_decoder()))
  use connected <- decode.field("Connected", decode.list(decode.int))
  use available <- decode.field("Available", decode.list(decode.int))
  use defense <- decode.field("Defense", decode.list(decode.int))
  use reach <- decode.field("Reach", decode.list(decode.int))
  let side = seat(role)
  let nodes = list.map(devices, fn(pair) { pair.0 })
  let ids = list.map(nodes, fn(n) { n.id })
  let charges =
    list.map(devices, fn(pair) { #({ pair.0 }.id, pair.1) }) |> dict.from_list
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
  let down =
    [0, 1]
    |> list.filter(fn(i) { value(offline, i) > tick })
    |> list.map(seat)
    |> set.from_list
  let board =
    grid.Board(
      dict.from_list(list.zip(ids, nodes)),
      links,
      projects,
      paused,
      down,
      charges,
    )
  let values =
    list.map2(nodes, list.zip(available, defense), fn(n, score) {
      #(n.id, case n.owner == side {
        True -> score.0
        False -> score.1
      })
    })
    |> dict.from_list
  let hits = list.map(pulses, fn(p) { p.0 })
  let locked =
    !ready
    || winner != -1
    || role == 2
    || value(offline, role) > tick
    || value(hits, role) > tick
  let data = grid.Telemetry(values, flows, locked)
  let frame =
    Frame(
      tick,
      winner,
      ready,
      computer,
      round,
      value(last, role),
      offline,
      hits,
      list.map(pulses, fn(p) { p.1 }),
      value(connected, role),
      dict.from_list(list.zip(ids, reach)),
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
        m,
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

fn act(m: Model, msg: grid.Msg) {
  let g = m.game
  let m = Model(..m, notice: "", copied: "")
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
    grid.CheckUpgrade(True), grid.Focus(id) ->
      request(m, "upgrade", id, 0, 0, 0)
    grid.ToggleLine(a, b), _ -> request(m, "switch", a, b, 0, 0)
    grid.Overload, grid.Focus(id) -> request(m, "overload", m.role, id, 0, 0)
    grid.EndTurn, _ | grid.Undo, _ | grid.Restart, _ | grid.Upgrade, _ -> #(
      m,
      effect.none(),
    )
    _, _ -> #(Model(..m, game: grid.update(g, msg)), effect.none())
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
      Model(..m, online: False, notice: note),
      effect.none(),
    )
    Status(_, _, note) -> #(Model(..m, notice: note), effect.none())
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
          #(
            Model(
              ..m,
              phase: Live,
              online: True,
              game: grid.observe(game, board, seat(role), data),
              frame:,
              role:,
              seq:,
              join:,
              watch:,
              notice:,
            ),
            effect.none(),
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
    Action(action) ->
      case m.phase {
        Local -> #(Model(..m, game: grid.update(m.game, action)), effect.none())
        Live -> act(m, action)
        _ -> #(m, effect.none())
      }
    Widen(a, b) -> build(m, grid.redraw(m.game, a, b))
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
