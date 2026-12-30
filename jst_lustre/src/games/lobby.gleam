//// Per-session game summaries. The room socket still owns board positions.

import gleam/dynamic/decode
import gleam/json
import gleam/list
import gleam/option.{type Option, None, Some}
import lustre/effect.{type Effect}
import session

pub type Game {
  Game(
    id: String,
    role: String,
    status: String,
    other: String,
    round: Int,
    version: Int,
  )
}

pub type Model {
  Model(started: Bool, rows: Option(List(Game)), pending: String, error: String)
}

pub type Msg {
  Received(String)
  Disconnected
  SessionChanged
  Reply(Game, accept: Bool)
  Answered(id: String, accepted: Bool, error: String)
}

type Frame {
  Snapshot(List(Game))
  Changed(Game)
}

@external(javascript, "./hnefatafl.ffi.mjs", "mine")
fn mine(
  receive: fn(String) -> Nil,
  offline: fn() -> Nil,
  changed: fn() -> Nil,
) -> Nil

@external(javascript, "./hnefatafl.ffi.mjs", "stop_mine")
fn stop_mine() -> Nil

@external(javascript, "./hnefatafl.ffi.mjs", "answer")
fn answer(
  id: String,
  version: Int,
  accept: Bool,
  done: fn(String) -> Nil,
) -> Nil

pub fn init() -> Model {
  Model(False, None, "", "")
}

/// Only an account with live access can list games, even on a guest browser.
pub fn can_list(auth: session.Session) -> Bool {
  session.permission_any(auth, ["hnefatafl.live"])
}

/// Subscribe on first use and keep the list warm across internal navigation.
pub fn sync(
  model: Model,
  active: Bool,
  reset: Bool,
  renew: Bool,
) -> #(Model, Effect(Msg)) {
  let model = case reset {
    True -> init()
    False -> model
  }
  case model.started, active, reset, renew {
    False, True, _, _ | True, _, _, True -> #(
      Model(..model, started: True),
      effect.from(fn(dispatch) {
        mine(
          fn(data) { dispatch(Received(data)) },
          fn() { dispatch(Disconnected) },
          fn() { dispatch(SessionChanged) },
        )
      }),
    )
    False, False, True, _ -> #(model, effect.from(fn(_) { stop_mine() }))
    _, _, _, _ -> #(model, effect.none())
  }
}

fn row() -> decode.Decoder(Game) {
  use id <- decode.field("id", decode.string)
  use role <- decode.field("role", decode.string)
  use status <- decode.field("status", decode.string)
  use other <- decode.field("other", decode.string)
  use round <- decode.field("round", decode.int)
  use version <- decode.field("invite_version", decode.int)
  decode.success(Game(id, role, status, other, round, version))
}

fn receive(model: Model, data: String) -> Model {
  let decoder =
    decode.one_of(decode.map(decode.list(row()), Snapshot), [
      decode.map(row(), Changed),
    ])
  case json.parse(data, decoder), model.rows {
    Ok(Snapshot(rows)), _ -> Model(..model, rows: Some(rows), error: "")
    Ok(Changed(game)), Some(rows) -> {
      let rest = list.filter(rows, fn(old) { old.id != game.id })
      let next = case game.status {
        "removed" -> rest
        _ -> [game, ..rest]
      }
      Model(..model, rows: Some(next))
    }
    _, _ ->
      Model(
        ..model,
        rows: None,
        error: "Could not read your games. Reload to try again.",
      )
  }
}

pub fn update(model: Model, msg: Msg) -> #(Model, Effect(Msg)) {
  case msg {
    Received(data) -> #(receive(model, data), effect.none())
    SessionChanged -> #(init(), effect.none())
    Disconnected -> #(
      Model(..model, rows: None, error: "Reconnecting to your games…"),
      effect.none(),
    )
    Reply(game, accept) ->
      case model.pending {
        "" -> #(
          Model(..model, pending: game.id, error: ""),
          effect.from(fn(dispatch) {
            answer(game.id, game.version, accept, fn(error) {
              dispatch(Answered(game.id, accept, error))
            })
          }),
        )
        _ -> #(model, effect.none())
      }
    Answered(_, _, error) -> #(
      Model(..model, pending: "", error:),
      effect.none(),
    )
  }
}
