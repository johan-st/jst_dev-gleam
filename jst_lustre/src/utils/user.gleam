import gleam/dynamic/decode.{type Decoder}
import gleam/http as gleam_http
import gleam/http/request
import gleam/json
import gleam/option.{type Option, None, Some}
import gleam/uri.{type Uri}
import lustre/effect.{type Effect}
import session
import utils/http
import utils/remote_data.{type RemoteData, NotInitialized} as rd

pub type UserFull {
  UserFull(
    id: String,
    revision: Int,
    username: String,
    email: String,
    unlisted: Bool,
    permissions: List(String),
  )
}

pub type UserUpdateResponse {
  UserUpdateResponse(
    id: String,
    revision: Int,
    username: String,
    email: String,
    unlisted: Option(Bool),
    password_changed: Bool,
  )
}

/// Password changes must never submit unsaved edits from the profile form.
pub type UserUpdateMeRequest {
  ChangeProfile(
    current: UserFull,
    username: String,
    email: String,
    unlisted: Bool,
  )
  ChangePassword(old_password: String, password: String)
}

fn user_full_decoder() -> Decoder(UserFull) {
  use id <- decode.field("id", decode.string)
  use revision <- decode.field("revision", decode.int)
  use username <- decode.field("username", decode.string)
  use email <- decode.field("email", decode.string)
  use unlisted <- decode.field("unlisted", decode.bool)
  use permissions <- decode.field("permissions", decode.list(decode.string))
  decode.success(UserFull(id, revision, username, email, unlisted, permissions))
}

fn user_update_response_decoder() -> Decoder(UserUpdateResponse) {
  use id <- decode.field("id", decode.string)
  use revision <- decode.field("revision", decode.int)
  use username <- decode.field("username", decode.string)
  use email <- decode.field("email", decode.string)
  use unlisted <- decode.optional_field(
    "unlisted",
    None,
    decode.map(decode.bool, Some),
  )
  use password_changed <- decode.field("passwordChanged", decode.bool)
  decode.success(UserUpdateResponse(
    id,
    revision,
    username,
    email,
    unlisted,
    password_changed,
  ))
}

/// Omit unchanged identity fields so Who only checks new values for uniqueness.
pub fn encode_user_update_me_request(req: UserUpdateMeRequest) -> String {
  let fields = case req {
    ChangePassword(old, new) -> [
      #("oldPassword", json.string(old)),
      #("password", json.string(new)),
    ]
    ChangeProfile(current, username, email, unlisted) -> {
      let fields = case username == "" || username == current.username {
        True -> []
        False -> [#("username", json.string(username))]
      }
      let fields = case email == "" || email == current.email {
        True -> fields
        False -> [#("email", json.string(email)), ..fields]
      }
      case unlisted == current.unlisted {
        True -> fields
        False -> [#("unlisted", json.bool(unlisted)), ..fields]
      }
    }
  }
  json.object(fields) |> json.to_string
}

/// Start one request when the profile page and an authenticated session
/// are both ready. Refreshing a session must not overwrite edits in progress.
pub fn load_profile(
  state: RemoteData(UserFull, http.HttpError),
  auth: session.Session,
  base_uri: Uri,
  on_result: fn(String, Result(UserFull, http.HttpError)) -> msg,
) -> #(RemoteData(UserFull, http.HttpError), Effect(msg)) {
  case
    state,
    session.subject(auth),
    session.permission_any(auth, ["profile.read"])
  {
    NotInitialized, Some(id), True -> #(
      rd.to_pending(state, None),
      user_get(on_result(id, _), base_uri, id),
    )
    NotInitialized, Some(id), False ->
      case session.permission_any(auth, ["profile.edit", "profile.password"]) {
        True -> #(
          rd.to_loaded(state, UserFull(id, 0, "", "", False, [])),
          effect.none(),
        )
        False -> #(state, effect.none())
      }
    _, _, _ -> #(state, effect.none())
  }
}

fn user_get(msg, base_uri: Uri, id: String) -> Effect(msg) {
  request.new()
  |> request.set_method(gleam_http.Get)
  |> request.set_path("/api/users/" <> id)
  |> add_base_uri(base_uri)
  |> http.send(http.expect_json(user_full_decoder(), msg))
}

pub fn user_update(
  msg,
  base_uri: Uri,
  id: String,
  req: UserUpdateMeRequest,
) -> Effect(msg) {
  request.new()
  |> request.set_method(gleam_http.Put)
  |> request.set_path("/api/users/" <> id)
  |> request.set_body(encode_user_update_me_request(req))
  |> add_base_uri(base_uri)
  |> http.send(http.expect_json(user_update_response_decoder(), msg))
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
