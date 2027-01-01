//// Personal ntfy.sh settings on the signed-in profile.

import gleam/option.{None, Some}
import gleam/string
import gleam/uri.{type Uri}
import lustre/attribute as attr
import lustre/effect.{type Effect}
import lustre/element.{type Element}
import lustre/element/html
import utils/http
import utils/notification.{type Preferences, Preferences}
import view/ui

/// Keep the draft separate so a test can only target the saved topic.
pub type Model {
  Loading
  Unavailable
  Ready(saved: Preferences, draft: String, status: Status)
}

/// Feedback for the current topic.
pub type Status {
  Idle
  Saving
  Testing
  Success(String)
  Failure(String)
}

/// Actions and service replies for the notifications section.
pub type Msg {
  Load
  Loaded(Result(Preferences, http.HttpError))
  Edit(String)
  Copy
  Copied(String, Bool)
  Save(Bool)
  Saved(Result(Preferences, http.HttpError))
  Test
  Tested(Result(String, http.HttpError))
}

@external(javascript, "../../app.ffi.mjs", "clipboard_copy")
fn clipboard_copy(text: String, done: fn(Bool) -> Nil) -> Nil

/// Load and change settings only within the current profile.
pub fn update(
  model: Model,
  msg: Msg,
  base_uri: Uri,
  id: String,
) -> #(Model, Effect(Msg)) {
  case model, msg {
    _, Load -> #(Loading, notification.preferences(base_uri, id, None, Loaded))
    Loading, Loaded(Ok(prefs)) -> #(
      Ready(prefs, prefs.topic, Idle),
      effect.none(),
    )
    Loading, Loaded(Error(_)) -> #(Unavailable, effect.none())
    Ready(saved, draft, Saving), Saved(result) -> {
      let next = case result {
        Ok(prefs) -> Ready(prefs, prefs.topic, Success("Settings saved."))
        Error(http.OtherError(409, _)) -> Unavailable
        Error(http.OtherError(400, _)) ->
          Ready(
            saved,
            draft,
            Failure(
              "Choose a non-reserved topic with 1–64 letters, digits, hyphens or underscores.",
            ),
          )
        Error(_) ->
          Ready(
            saved,
            draft,
            Failure("Could not save your settings. Try again."),
          )
      }
      #(next, effect.none())
    }
    Ready(saved, draft, Testing), Tested(result) -> {
      let status = case result {
        Ok(_) -> Success("Test sent. Check your ntfy app.")
        Error(_) -> Failure("Test failed. Check your topic and try again.")
      }
      #(Ready(saved, draft, status), effect.none())
    }
    Ready(_, _, Saving), _ | Ready(_, _, Testing), _ -> #(model, effect.none())
    Ready(saved, _, _), Edit(value) -> #(
      Ready(saved, value, Idle),
      effect.none(),
    )
    Ready(_, draft, _), Copy -> #(
      model,
      effect.from(fn(dispatch) {
        clipboard_copy(string.trim(draft), fn(ok) {
          dispatch(Copied(draft, ok))
        })
      }),
    )
    Ready(saved, draft, _), Copied(topic, ok) if draft == topic -> {
      let status = case ok {
        True -> Success("Topic copied.")
        False -> Failure("Select the topic and copy it manually.")
      }
      #(Ready(saved, draft, status), effect.none())
    }
    Ready(saved, draft, _), Save(enabled) -> {
      let topic = case enabled {
        True -> string.trim(draft)
        False -> saved.topic
      }
      #(
        Ready(saved, draft, Saving),
        notification.preferences(
          base_uri,
          id,
          Some(Preferences(topic, enabled, saved.revision)),
          Saved,
        ),
      )
    }
    Ready(saved, draft, _), Test if saved.enabled && saved.topic == draft -> #(
      Ready(saved, draft, Testing),
      notification.send_test(base_uri, id, Tested),
    )
    _, _ -> #(model, effect.none())
  }
}

/// Render the destination, subscription instructions and delivery controls.
pub fn view(model: Model) -> Element(Msg) {
  ui.card_with_title("notifications", "Notifications", [
    case model {
      Ready(Preferences(_, True, _), _, _) ->
        ui.status_badge("On", ui.ColorTeal)
      Ready(_, _, _) -> ui.status_badge("Off", ui.ColorNeutral)
      _ -> element.none()
    },
    case model {
      Loading -> ui.loading_state("Loading notifications", None, ui.ColorTeal)
      Unavailable ->
        ui.error_state(
          ui.ErrorGeneric,
          "Notification settings need refreshing",
          "Reload your latest settings before making changes.",
          Some(Load),
        )
      Ready(saved, draft, status) -> form(saved, draft, status)
    },
  ])
}

fn button_state(disabled: Bool) -> ui.ButtonState {
  case disabled {
    True -> ui.ButtonStateDisabled
    False -> ui.ButtonStateNormal
  }
}

fn form(saved: Preferences, draft: String, status: Status) -> Element(Msg) {
  let busy = status == Saving || status == Testing
  let changed = draft != saved.topic
  let empty = string.trim(draft) == ""
  html.div([attr.class("max-w-xl space-y-4")], [
    html.p([attr.class("text-zinc-300")], [
      html.text(
        "Get alerts for game invitations, turns and private chat replies. Mute individual chats in Conversation options.",
      ),
    ]),
    ui.form_field(
      "ntfy.sh topic",
      "ntfy-topic",
      "topic",
      "text",
      False,
      draft,
      Some(Edit),
      [
        attr.disabled(busy),
        attr.autocomplete("off"),
        attr.attribute("spellcheck", "false"),
        attr.attribute("autocapitalize", "none"),
      ],
    ),
    ui.button_on_click(
      "Copy",
      ui.ColorNeutral,
      button_state(busy || empty),
      Copy,
    ),
    case saved.enabled {
      False -> ui.help_text("Subscribe to this topic in the ntfy app on each device. Then select Enable notifications and Send test here.")
      True if changed -> ui.help_text("Subscribe to the new topic on each device before saving.")
      True -> element.none()
    },
    ui.help_text("Keep this topic secret. Anyone who knows it can read and send messages."),
    html.div([attr.class("flex flex-wrap gap-3")], [
      case saved.enabled, changed {
        True, False -> element.none()
        enabled, _ ->
          ui.button_on_click(
            case enabled {
              True -> "Save topic"
              False -> "Enable notifications"
            },
            ui.ColorTeal,
            button_state(busy || empty),
            Save(True),
          )
      },
      case saved.enabled {
        False -> element.none()
        True ->
          ui.button_on_click(
            case status {
              Testing -> "Sending…"
              _ -> "Send test"
            },
            ui.ColorTeal,
            button_state(busy || changed),
            Test,
          )
      },
      case saved.enabled {
        False -> element.none()
        True ->
          ui.button_on_click(
            "Turn off",
            ui.ColorNeutral,
            button_state(busy),
            Save(False),
          )
      },
    ]),
    html.div([attr.attribute("role", "status"), attr.class("text-sm")], [
      case status {
        Success(text) -> ui.notice(text, ui.ColorTeal, False, None)
        Failure(text) -> ui.notice(text, ui.ColorRed, False, None)
        Saving -> html.text("Saving…")
        _ -> element.none()
      },
    ]),
  ])
}
