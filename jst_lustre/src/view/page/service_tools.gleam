import gleam/dynamic/decode
import gleam/http as method
import gleam/http/request
import gleam/json
import gleam/list
import gleam/option.{None}
import gleam/result
import gleam/string
import gleam/uri
import lustre/attribute as attr
import lustre/effect.{type Effect}
import lustre/element.{type Element}
import lustre/element/html
import session
import utils/http
import utils/short_url
import view/ui

/// Route-local service actions. Keep drafts and in-flight requests independent
/// of the records arriving on the shared socket.
pub type Model {
  Model(
    owner: String,
    input: String,
    generation: Int,
    status: Status,
    reports: List(Report),
  )
}

pub type Status {
  Ready
  Saving
  Saved(String)
  Failed
}

pub type Action {
  ReportRoom(String)
  ReportMessage(String, String)
  Hide(String, String)
  CloseRoom(String)
  Game(String, String)
  Inbox(String)
  Destination(String)
}

pub type Report {
  Report(room: String, message: String)
}

fn report_decoder() {
  use room <- decode.field("Room", decode.string)
  use message <- decode.field("Message", decode.string)
  decode.success(Report(room, message))
}

pub type Msg {
  Owner(String)
  Input(String)
  Submit(Action)
  LoadReports
  Reports(Int, Result(List(Report), http.HttpError))
  Finished(Int, String, String, Result(String, http.HttpError))
}

/// Start a fresh page. Late responses from a previous page are ignored.
pub fn empty(generation: Int) -> Model {
  Model("", "", generation, Ready, [])
}

/// Build commands from the current model at submission time.
pub fn update(model: Model, msg: Msg, base: uri.Uri) -> #(Model, Effect(Msg)) {
  case msg {
    Owner(owner) -> #(Model(..model, owner:), effect.none())
    Input(input) -> #(
      Model(..model, input:, status: case model.status {
        Saving -> Saving
        _ -> Ready
      }),
      effect.none(),
    )
    LoadReports if model.status == Saving -> #(model, effect.none())
    LoadReports -> {
      let generation = model.generation + 1
      #(
        Model(..model, generation:, reports: [], status: Saving),
        http.get(
          result.unwrap(uri.origin(base), "") <> "/api/chat/reports",
          http.expect_json(decode.list(report_decoder()), Reports(generation, _)),
        ),
      )
    }
    Reports(id, _) if id != model.generation -> #(model, effect.none())
    Reports(_, Ok(reports)) -> #(
      Model(..model, reports:, status: case reports {
        [] -> Saved("No open reports.")
        _ -> Ready
      }),
      effect.none(),
    )
    Reports(_, Error(_)) -> #(Model(..model, status: Failed), effect.none())
    Submit(_) if model.status == Saving -> #(model, effect.none())
    Submit(action) -> {
      let #(verb, path, body, notice) =
        command(action, string.trim(model.input))
      let origin = result.unwrap(uri.origin(base), "")
      case request.to(origin <> path) {
        Error(_) -> #(Model(..model, status: Failed), effect.none())
        Ok(req) -> {
          let generation = model.generation + 1
          #(
            Model(..model, generation:, status: Saving),
            req
              |> request.set_method(verb)
              |> request.set_header("Content-Type", "application/json")
              |> request.set_body(json.to_string(json.object(body)))
              |> http.send(
                http.expect_text(Finished(generation, notice, model.input, _)),
              ),
          )
        }
      }
    }
    Finished(id, _, _, _) if id != model.generation -> #(model, effect.none())
    Finished(_, notice, sent, Ok(_)) -> #(
      Model(
        ..model,
        reports: [],
        input: case model.input == sent {
          True -> ""
          False -> model.input
        },
        status: Saved(notice),
      ),
      effect.none(),
    )
    Finished(_, _, _, Error(_)) -> #(
      Model(..model, status: Failed),
      effect.none(),
    )
  }
}

fn command(action: Action, input: String) {
  let chat = fn(id) { "/api/chat/" <> uri.percent_encode(id) }
  case action {
    ReportRoom(id) -> #(
      method.Post,
      chat(id) <> "/report",
      [],
      "Room reported.",
    )
    ReportMessage(id, message) -> #(
      method.Post,
      chat(id) <> "/report?message=" <> uri.percent_encode(message),
      [],
      "Message reported.",
    )
    Hide(id, msg) -> #(
      method.Post,
      chat(id) <> "/hide?message=" <> uri.percent_encode(msg),
      [],
      "Message hidden.",
    )
    CloseRoom(id) -> #(method.Post, chat(id) <> "/close", [], "Room closed.")
    Game(id, op) -> #(
      method.Post,
      "/api/games/hnefatafl/" <> uri.percent_encode(id) <> "/" <> op,
      [],
      case op {
        "report" -> "Game reported."
        "close" -> "Game closed."
        _ -> "Game links revoked."
      },
    )
    Inbox(mode) -> #(method.Post, "/api/notifications/" <> mode, [], case mode {
      "pause" -> "Inbox paused."
      _ -> "Inbox resumed."
    })
    Destination(id) -> #(
      method.Put,
      "/api/url/" <> uri.percent_encode(id),
      [#("targetUrl", json.string(input))],
      "Destination updated.",
    )
  }
}

/// Show the optional target only to someone with cross-owner creation rights.
pub fn owner_field(
  model: Model,
  auth: session.Session,
  key: String,
) -> Element(Msg) {
  case list.contains(session.wide(auth), key) {
    False -> element.none()
    True ->
      ui.form_input(
        "Owner ID (optional)",
        model.owner,
        "Leave blank for your account",
        "text",
        False,
        None,
        Owner,
      )
  }
}

fn state(model: Model) {
  case model.status {
    Saving -> ui.ButtonStatePending
    _ -> ui.ButtonStateNormal
  }
}

/// Display the result of the last operation on the current page.
pub fn feedback(model: Model) -> Element(Msg) {
  case model.status {
    Saved(text) -> ui.notice(text, ui.ColorGreen, False, None)
    Failed ->
      ui.notice(
        "Action failed. Check your access and the current item.",
        ui.ColorRed,
        False,
        None,
      )
    _ -> element.none()
  }
}

fn field(
  model: Model,
  action: Action,
  label: String,
  placeholder: String,
  button: String,
  kind: String,
) {
  ui.action_form(Submit(action), [
    ui.form_input(label, model.input, placeholder, kind, True, None, Input),
    ui.submit(button, ui.ColorTeal, case string.trim(model.input) {
      "" -> ui.ButtonStateDisabled
      _ -> state(model)
    }),
  ])
}

/// Destination changes are independent of suspension and restoration.
pub fn destination(
  model: Model,
  auth: session.Session,
  link: short_url.ShortUrl,
) -> Element(Msg) {
  case session.allowed(auth, link.created_by, "url.edit") && !link.suspended {
    True ->
      ui.card("edit-destination", [
        field(
          model,
          Destination(link.id),
          "New destination",
          link.target_url,
          "Update destination",
          "url",
        ),
        feedback(model),
      ])
    False -> element.none()
  }
}

/// Only show applicable actions in a service's management area.
fn actions(
  model: Model,
  title: String,
  buttons: List(#(Bool, String, Action)),
) -> Element(Msg) {
  let items =
    list.filter_map(buttons, fn(b) {
      case b {
        #(True, label, action) ->
          Ok(ui.button_on_click(
            label,
            ui.ColorPink,
            state(model),
            Submit(action),
          ))
        _ -> Error(Nil)
      }
    })
  case items {
    [] -> element.none()
    _ ->
      ui.card_with_title("service-actions", title, [
        ui.content_container(items),
        feedback(model),
      ])
  }
}

/// Only players may report. Management does not require joining a seat.
pub fn game(
  model: Model,
  auth: session.Session,
  id: String,
  player: Bool,
) -> Element(Msg) {
  let report =
    player
    && {
      auth == session.Unauthenticated
      || session.permission_any(auth, ["hnefatafl.live"])
    }
  let close = session.permission_any(auth, ["hnefatafl.close"])
  let revoke = session.permission_any(auth, ["hnefatafl.revoke_links"])
  case report, close, revoke {
    True, False, False ->
      html.div([attr.class("flex flex-row-reverse flex-wrap items-start gap-2 mt-2")], [
        ui.compact_action(
          "Report game",
          "Report game",
          ui.ColorNeutral,
          state(model),
          Submit(Game(id, "report")),
        ),
        feedback(model),
      ])
    _, _, _ ->
      actions(model, "Game controls", [
        #(report, "Report game", Game(id, "report")),
        #(close, "Close reported game", Game(id, "close")),
        #(
          revoke,
          "Revoke invitation and spectator links",
          Game(id, "revoke_links"),
        ),
      ])
  }
}

/// These controls change the shared contact inbox.
pub fn inbox(model: Model, auth: session.Session) -> Element(Msg) {
  let allowed = session.permission_any(auth, ["notification.configure"])
  actions(model, "Contact inbox", [
    #(allowed, "Pause inbox", Inbox("pause")),
    #(allowed, "Resume inbox", Inbox("resume")),
  ])
}

/// Show only the IDs returned for this moderator's current grants.
pub fn moderation(model: Model, auth: session.Session) -> Element(Msg) {
  case
    list.contains(session.wide(auth), "chat.close")
    || session.permission_any(auth, ["chat.hide"])
  {
    False -> element.none()
    True -> {
      let items =
        list.map(model.reports, fn(report) {
          let #(label, command) = case report.message {
            "" -> #("Close reported room", CloseRoom(report.room))
            id -> #("Hide reported message", Hide(report.room, id))
          }
          ui.content_container([
            ui.help_text("Room " <> report.room),
            case report.message {
              "" -> element.none()
              id -> ui.help_text("Message " <> id)
            },
            ui.button_on_click(
              label,
              ui.ColorPink,
              state(model),
              Submit(command),
            ),
          ])
        })
      ui.card_with_title("moderation", "Chat moderation", [
        ui.button_on_click(
          "Load reports",
          ui.ColorTeal,
          state(model),
          LoadReports,
        ),
        feedback(model),
        ..items
      ])
    }
  }
}
