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
    branch: Int,
    version: Int,
  )
}

pub type Model {
  Model(
    started: Bool,
    rows: Option(List(Game)),
    pending: Option(Pending),
    error: String,
  )
}

pub type Pending {
  Pending(id: String, attempt: String, stage: Stage)
}

pub type Stage {
  Accepting
  Declining
  Checking
  Opening
}

pub type Msg {
  Received(String)
  Disconnected
  SessionChanged
  Reply(Game, accept: Bool)
  Answered(attempt: String, error: String)
  CheckExpired(attempt: String)
}

type Frame {
  Snapshot(List(Game))
  Changed(Game)
}

@external(javascript, "./hnefatafl.ffi.mjs", "mine")
fn mine(
  attempt: String,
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
  attempt: String,
  done: fn(String) -> Nil,
) -> Nil

@external(javascript, "./hnefatafl.ffi.mjs", "newAttempt")
fn new_attempt() -> String

@external(javascript, "../diagnostics.ffi.mjs", "report")
fn report(event: String, attempt: String) -> Nil

@external(javascript, "../app.ffi.mjs", "set_timeout")
fn set_timeout(callback: fn() -> Nil, delay: Int) -> Nil

pub fn init() -> Model {
  Model(False, None, None, "")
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
  let model = case reset, active, model.pending {
    True, _, _ -> init()
    // Keep the list warm, but never let a late response redirect another page.
    False, False, Some(_) -> Model(..model, pending: None, error: "")
    _, _, _ -> model
  }
  case model.started, active, reset, renew {
    False, True, _, _ | True, _, _, True -> #(
      Model(..model, started: True),
      effect.from(fn(dispatch) {
        let attempt = case model.pending {
          Some(Pending(_, attempt, Checking)) -> attempt
          _ -> ""
        }
        mine(
          attempt,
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
  use branch <- decode.optional_field("branch", 0, decode.int)
  decode.success(Game(id, role, status, other, round, branch, version))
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

/// A pending acceptance can be confirmed by HTTP or the private game feed.
/// Only the transition into Opening should push a new history entry.
pub fn opening(model: Model) -> Option(Pending) {
  case model.pending {
    Some(Pending(stage: Opening, ..)) -> model.pending
    _ -> None
  }
}

fn confirm(model: Model, pending: Pending) -> Model {
  Model(..model, pending: Some(Pending(..pending, stage: Opening)), error: "")
}

fn reconcile(model: Model) -> Model {
  case model.pending, model.rows {
    Some(pending), Some(rows)
      if pending.stage == Accepting || pending.stage == Checking
    -> {
      let seated =
        list.any(rows, fn(row) {
          row.id == pending.id
          && { row.role == "attackers" || row.role == "defenders" }
          && list.contains(
            ["playing", "turn", "rematch", "offered", "won", "lost", "draw"],
            row.status,
          )
        })
      case seated {
        True -> confirm(model, pending)
        False -> model
      }
    }
    _, _ -> model
  }
}

pub fn update(model: Model, msg: Msg) -> #(Model, Effect(Msg)) {
  case msg {
    Received(data) -> #(reconcile(receive(model, data)), effect.none())
    SessionChanged -> #(init(), effect.none())
    Disconnected -> #(
      Model(..model, rows: None, error: "Reconnecting to your games…"),
      effect.none(),
    )
    Reply(game, accept) ->
      case model.pending {
        None -> {
          let attempt = new_attempt()
          let stage = case accept {
            True -> Accepting
            False -> Declining
          }
          #(
            Model(
              ..model,
              pending: Some(Pending(game.id, attempt, stage)),
              error: "",
            ),
            effect.from(fn(dispatch) {
              answer(game.id, game.version, accept, attempt, fn(error) {
                dispatch(Answered(attempt, error))
              })
            }),
          )
        }
        _ -> #(model, effect.none())
      }
    Answered(attempt, error) ->
      case model.pending {
        Some(p)
          if p.attempt == attempt
          && { p.stage == Accepting || p.stage == Declining }
        ->
          case p.stage, error {
            Accepting, "" -> #(confirm(model, p), effect.none())
            Accepting, "unconfirmed" -> {
              // Fetch a fresh private snapshot in case we also missed the
              // directory delta. Never resend the acceptance automatically.
              let checking =
                Model(
                  ..model,
                  pending: Some(Pending(..p, stage: Checking)),
                  error: "Checking whether you joined…",
                )
              let #(model, refresh) = sync(checking, True, False, True)
              #(
                model,
                effect.batch([
                  refresh,
                  effect.from(fn(dispatch) {
                    set_timeout(fn() { dispatch(CheckExpired(attempt)) }, 4000)
                  }),
                ]),
              )
            }
            _, _ -> #(Model(..model, pending: None, error:), effect.none())
          }
        _ -> #(model, effect.none())
      }
    CheckExpired(attempt) ->
      case model.pending {
        Some(Pending(_, current, Checking)) if current == attempt -> #(
          Model(
            ..model,
            pending: None,
            error: "We couldn’t confirm the join. Check Your games or try accepting again.",
          ),
          effect.from(fn(_) { report("accept_check_timeout", attempt) }),
        )
        _ -> #(model, effect.none())
      }
  }
}
