import gleam/dynamic/decode.{type Decoder}
import gleam/http as gleam_http
import gleam/http/request
import gleam/json.{type Json}
import gleam/option.{None, Some}
import gleam/uri.{type Uri}
import lustre/effect.{type Effect}
import utils/http

pub type NotificationRequest {
  NotificationRequest(message: String)
}

pub type NotificationResponse {
  NotificationResponse(status: String, message: String, id: String)
}

/// One account's saved ntfy.sh destination and opt-in.
pub type Preferences {
  Preferences(topic: String, enabled: Bool, revision: Int)
}

fn preferences_path(id: String) -> String {
  "/api/users/" <> id <> "/notifications"
}

fn preferences_decoder() -> Decoder(Preferences) {
  use topic <- decode.field("topic", decode.string)
  use enabled <- decode.field("enabled", decode.bool)
  use revision <- decode.field("revision", decode.int)
  decode.success(Preferences(topic, enabled, revision))
}

/// Fetch the signed-in user's stable topic, or replace their preferences.
pub fn preferences(
  base_uri: Uri,
  id: String,
  change: option.Option(Preferences),
  msg: fn(Result(Preferences, http.HttpError)) -> msg,
) -> Effect(msg) {
  let req =
    request.new()
    |> request.set_path(preferences_path(id))
    |> add_base_uri(base_uri)
  let req = case change {
    None -> req
    Some(prefs) -> {
      let body =
        json.object([
          #("topic", json.string(prefs.topic)),
          #("revision", json.int(prefs.revision)),
          #("enabled", json.bool(prefs.enabled)),
        ])
      req
      |> request.set_method(gleam_http.Put)
      |> request.set_header("Content-Type", "application/json")
      |> request.set_body(json.to_string(body))
    }
  }
  http.send(req, http.expect_json(preferences_decoder(), msg))
}

/// The service chooses the recipient and the test message.
pub fn send_test(
  base_uri: Uri,
  id: String,
  msg: fn(Result(String, http.HttpError)) -> msg,
) -> Effect(msg) {
  request.new()
  |> request.set_method(gleam_http.Post)
  |> request.set_path(preferences_path(id) <> "/test")
  |> request.set_header("Content-Type", "application/json")
  |> request.set_body("{}")
  |> add_base_uri(base_uri)
  |> http.send(http.expect_text(msg))
}

/// Contact failures leave the draft intact. Never show raw service responses.
pub fn contact_error(error: http.HttpError) -> String {
  case error {
    http.Unauthorized -> "Sign in again before sending your message."
    http.OtherError(403, _) -> "This account can’t send one-way messages."
    http.OtherError(429, _) ->
      "Please wait a minute before sending another message."
    http.OtherError(503, _) ->
      "The inbox is unavailable right now. Try again later."
    http.NetworkError ->
      "Couldn’t confirm delivery. Check your connection before trying again."
    _ -> "Couldn’t confirm delivery. Your message is still here."
  }
}

pub fn create_notification_request(message: String) -> NotificationRequest {
  NotificationRequest(message: message)
}

pub fn send_notification(
  msg,
  base_uri: Uri,
  request: NotificationRequest,
) -> Effect(msg) {
  let body = encode_request(request) |> json.to_string

  request.new()
  |> request.set_method(gleam_http.Post)
  |> request.set_path("/api/notifications")
  |> request.set_body(body)
  |> add_base_uri(base_uri)
  |> http.send(http.expect_json(notification_response_decoder(), msg))
}

fn encode_request(request: NotificationRequest) -> Json {
  json.object([#("message", json.string(request.message))])
}

fn notification_response_decoder() -> Decoder(NotificationResponse) {
  use status <- decode.field("status", decode.string)
  use message <- decode.field("message", decode.string)
  use id <- decode.field("id", decode.string)
  decode.success(NotificationResponse(status, message, id))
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
