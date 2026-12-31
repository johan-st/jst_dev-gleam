import gleam/dynamic/decode.{type Decoder}
import gleam/http as gleam_http
import gleam/http/request
import gleam/json
import gleam/list
import gleam/option.{type Option, None, Some}
import gleam/uri.{type Uri}
import lustre/effect.{type Effect}
import session
import utils/http
import utils/remote_data.{type RemoteData, NotInitialized} as rd

/// Editable personal details. Account and invitation IDs never enter the form.
pub type Fields {
  Fields(
    username: String,
    email: String,
    first_name: String,
    last_name: String,
    birthday: String,
  )
}

pub const empty_fields = Fields("", "", "", "", "")

/// A single edit applies to the latest draft even before the next render.
pub type Edit {
  Username(String)
  Email(String)
  FirstName(String)
  LastName(String)
  Birthday(String)
}

pub fn edit(fields: Fields, change: Edit) -> Fields {
  case change {
    Username(username) -> Fields(..fields, username:)
    Email(email) -> Fields(..fields, email:)
    FirstName(first_name) -> Fields(..fields, first_name:)
    LastName(last_name) -> Fields(..fields, last_name:)
    Birthday(birthday) -> Fields(..fields, birthday:)
  }
}

pub type UserFull {
  UserFull(
    id: String,
    revision: Int,
    fields: Fields,
    unlisted: Bool,
    permissions: List(String),
  )
}

pub type UserUpdateResponse {
  UserUpdateResponse(
    id: String,
    revision: Int,
    username: Option(String),
    email: Option(String),
    first_name: Option(String),
    last_name: Option(String),
    birthday: Option(String),
    unlisted: Option(Bool),
    password_changed: Bool,
  )
}

/// Password changes must never submit unsaved edits from the profile form.
pub type UserUpdateMeRequest {
  ChangeProfile(current: UserFull, fields: Fields, unlisted: Bool)
  ChangePassword(old_password: String, password: String)
}

fn user_full_decoder() -> Decoder(UserFull) {
  use id <- decode.field("id", decode.string)
  use revision <- decode.field("revision", decode.int)
  use username <- decode.field("username", decode.string)
  use email <- decode.optional_field("email", "", decode.string)
  use first_name <- decode.optional_field("firstName", "", decode.string)
  use last_name <- decode.optional_field("lastName", "", decode.string)
  use birthday <- decode.optional_field("birthday", "", decode.string)
  use unlisted <- decode.field("unlisted", decode.bool)
  use permissions <- decode.field("permissions", decode.list(decode.string))
  let fields = Fields(username, email, first_name, last_name, birthday)
  decode.success(UserFull(id, revision, fields, unlisted, permissions))
}

fn user_update_response_decoder() -> Decoder(UserUpdateResponse) {
  use id <- decode.field("id", decode.string)
  use revision <- decode.field("revision", decode.int)
  let text = decode.map(decode.string, Some)
  use username <- decode.optional_field("username", None, text)
  use email <- decode.optional_field("email", None, text)
  use first_name <- decode.optional_field("firstName", None, text)
  use last_name <- decode.optional_field("lastName", None, text)
  use birthday <- decode.optional_field("birthday", None, text)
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
    first_name,
    last_name,
    birthday,
    unlisted,
    password_changed,
  ))
}

/// A missing field is unchanged. An empty string explicitly clears its value.
pub fn saved_profile(current: UserFull, updated: UserUpdateResponse) -> UserFull {
  let before = current.fields
  UserFull(
    ..current,
    revision: updated.revision,
    unlisted: option.unwrap(updated.unlisted, current.unlisted),
    fields: Fields(
      option.unwrap(updated.username, before.username),
      option.unwrap(updated.email, before.email),
      option.unwrap(updated.first_name, before.first_name),
      option.unwrap(updated.last_name, before.last_name),
      option.unwrap(updated.birthday, before.birthday),
    ),
  )
}

/// Submit only edited fields, including explicitly cleared optional details.
pub fn encode_user_update_me_request(req: UserUpdateMeRequest) -> String {
  let fields = case req {
    ChangePassword(old, new) -> [
      #("oldPassword", json.string(old)),
      #("password", json.string(new)),
    ]
    ChangeProfile(current, draft, unlisted) -> {
      let old = current.fields
      let fields =
        [
          #("username", old.username, draft.username),
          #("email", old.email, draft.email),
          #("firstName", old.first_name, draft.first_name),
          #("lastName", old.last_name, draft.last_name),
          #("birthday", old.birthday, draft.birthday),
        ]
        |> list.filter_map(fn(pair) {
          let #(key, before, after) = pair
          case before == after {
            True -> Error(Nil)
            False -> Ok(#(key, json.string(after)))
          }
        })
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
          rd.to_loaded(state, UserFull(id, 0, empty_fields, False, [])),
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
