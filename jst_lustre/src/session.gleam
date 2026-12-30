import birl
import gleam/dynamic/decode.{type Decoder}
import gleam/http as gleam_http
import gleam/http/request
import gleam/int
import gleam/json
import gleam/list
import gleam/option.{type Option, None, Some}
import gleam/uri.{type Uri}
import lustre/effect.{type Effect}
import utils/http

pub type Session {
  Pending
  Unauthenticated
  Authenticated(session: SessionAuthenticated)
}

pub opaque type SessionAuthenticated {
  SessionAuthenticated(
    subject: String,
    expiry: Int,
    permissions: List(String),
    wide: List(String),
  )
}

// API -------------------------------------------------------------------------

pub fn permissions(session: Session) -> List(String) {
  case session {
    Pending -> []
    Unauthenticated -> []
    Authenticated(SessionAuthenticated(_, _, permissions, _)) -> permissions
  }
}

pub fn permission_any(session: Session, any: List(String)) -> Bool {
  list.any(permissions(session), fn(has) {
    list.any(any, fn(want) { want == has })
  })
}

pub fn subject(session: Session) -> Option(String) {
  case session {
    Pending -> None
    Unauthenticated -> None
    Authenticated(SessionAuthenticated(subject, _, _, _)) -> Some(subject)
  }
}

// EFFECTS ---------------------------------------------------------------------

@external(javascript, "./app.ffi.mjs", "watch_session")
fn watch_session(changed: fn() -> Nil) -> Nil

@external(javascript, "./app.ffi.mjs", "notify_session")
fn notify_session() -> Nil

/// Invalidate private views after another tab changes the session cookie.
pub fn watch_changes(changed: msg) -> Effect(msg) {
  effect.from(fn(dispatch) { watch_session(fn() { dispatch(changed) }) })
}

/// Announce explicit login and logout only. Checks and refreshes stay local.
pub fn notify_change() -> Effect(msg) {
  effect.from(fn(_) { notify_session() })
}

pub fn login(
  msg,
  username: String,
  password: String,
  base_uri: Uri,
) -> Effect(msg) {
  let body =
    json.object([
      #("username", json.string(username)),
      #("password", json.string(password)),
    ])
    |> json.to_string

  request.new()
  |> request.set_method(gleam_http.Post)
  |> request.set_path("/api/auth")
  |> request.set_body(body)
  |> add_base_uri(base_uri)
  |> http.send(http.expect_json(session_decoder(), msg))
}

pub fn auth_check(msg, base_uri: Uri) -> Effect(msg) {
  request.new()
  |> request.set_method(gleam_http.Get)
  |> request.set_path("/api/auth")
  |> request.set_header("credentials", "include")
  |> add_base_uri(base_uri)
  |> http.send(http.expect_json(session_decoder(), msg))
}

pub fn auth_logout(msg, base_uri: Uri) -> Effect(a) {
  request.new()
  |> request.set_method(gleam_http.Get)
  |> request.set_path("/api/auth/logout")
  |> request.set_header("credentials", "include")
  |> add_base_uri(base_uri)
  |> http.send(http.expect_text(msg))
}

// Schedule a refresh call at half the remaining lifetime until expiry.
pub fn schedule_refresh(
  msg,
  _base_uri: Uri,
  expiry_unix_seconds: Int,
) -> Effect(msg) {
  let now_seconds = birl.to_unix(birl.now())
  let remaining_seconds = case expiry_unix_seconds - now_seconds {
    n if n < 0 -> 0
    n -> n
  }
  let delay_ms = int.max(remaining_seconds * 500, 0)
  // half in milliseconds

  effect.from(fn(dispatch) { set_timeout(fn() { dispatch(msg) }, delay_ms) })
}

pub fn refresh(msg, base_uri: Uri) -> Effect(msg) {
  // POST /api/auth/refresh returns same session shape
  request.new()
  |> request.set_method(gleam_http.Post)
  |> request.set_path("/api/auth/refresh")
  |> request.set_header("credentials", "include")
  |> add_base_uri(base_uri)
  |> http.send(http.expect_json(session_decoder(), msg))
}

@external(javascript, "./app.ffi.mjs", "set_timeout")
fn set_timeout(callback: fn() -> Nil, delay: Int) -> Nil

// Accessors -------------------------------------------------------------------

pub fn expiry(session: Session) -> Option(Int) {
  case session {
    Authenticated(SessionAuthenticated(_, expiry, _, _)) -> Some(expiry)
    _ -> None
  }
}

fn add_base_uri(req, base_uri: Uri) {
  let req = case base_uri.scheme {
    Some("http") -> req |> request.set_scheme(gleam_http.Http)
    Some("https") -> req |> request.set_scheme(gleam_http.Https)
    _ -> req |> request.set_scheme(gleam_http.Https)
  }

  let req = case base_uri.host {
    Some(host) -> req |> request.set_host(host)
    None -> req
  }

  let req = case base_uri.port {
    Some(port) -> req |> request.set_port(port)
    None -> req
  }

  req
}

// DECODERS --------------------------------------------------------------------

pub fn auth_logout_decoder() -> Decoder(String) {
  use result <- decode.field("result", decode.string)
  decode.success(result)
}

pub fn session_decoder() -> Decoder(Session) {
  authenticated_decoder()
  |> decode.then(fn(sess) { decode.success(Authenticated(sess)) })
}

pub fn authenticated_decoder() -> Decoder(SessionAuthenticated) {
  use subject <- decode.field("subject", decode.string)
  use expires_at <- decode.field("expiresAt", decode.int)
  use permissions <- decode.field("permissions", decode.list(decode.string))
  use wide <- decode.optional_field("wide", [], decode.list(decode.string))
  decode.success(SessionAuthenticated(subject, expires_at, permissions, wide))
}

/// Broad acting hints are for rendering only. The server verifies each path.
pub fn wide(session: Session) -> List(String) {
  case session {
    Authenticated(s) -> s.wide
    _ -> []
  }
}

/// Does this account have the requested action on this owner's resource?
pub fn allowed(session: Session, owner: String, key: String) -> Bool {
  permission_any(session, [key])
  && { subject(session) == Some(owner) || list.contains(wide(session), key) }
}
