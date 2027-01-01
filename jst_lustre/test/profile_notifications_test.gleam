import gleam/string
import gleam/uri
import gleeunit/should
import lustre/element
import utils/http
import utils/notification.{Preferences}
import view/page/profile_notifications as alerts

fn step(model: alerts.Model, msg: alerts.Msg) -> alerts.Model {
  let assert Ok(base) = uri.parse("https://jst.dev/profile")
  let #(next, _) = alerts.update(model, msg, base, "alice")
  next
}

fn render(model: alerts.Model) -> String {
  model |> alerts.view |> element.to_string
}

pub fn opt_in_and_test_notification_test() {
  let initial = Preferences("jst-random", False, 1)
  let off = step(alerts.Loading, alerts.Loaded(Ok(initial)))
  render(off) |> string.contains("jst-random") |> should.be_true
  render(off) |> string.contains("Enable notifications") |> should.be_true
  render(off) |> string.contains(">Send test<") |> should.be_false
  render(off) |> string.contains("Subscribe to this topic") |> should.be_true
  step(off, alerts.Test) |> should.equal(off)

  let saving = step(off, alerts.Save(True))
  step(saving, alerts.Test) |> should.equal(saving)
  let enabled = Preferences(initial.topic, True, 1)
  let on = step(saving, alerts.Saved(Ok(enabled)))
  render(on) |> string.contains(">Send test<") |> should.be_true
  render(on) |> string.contains("Subscribe to this topic") |> should.be_false
  render(on) |> string.contains("Keep this topic secret") |> should.be_true
  let sending = step(on, alerts.Test)
  step(sending, alerts.Test) |> should.equal(sending)
  step(sending, alerts.Tested(Ok("")))
  |> render
  |> string.contains("Test sent")
  |> should.be_true
  step(on, alerts.Save(False))
  |> step(alerts.Saved(Ok(initial)))
  |> step(alerts.Test)
  |> render
  |> string.contains(">Send test<")
  |> should.be_false
}

pub fn unsaved_topic_cannot_receive_tests_test() {
  let saved = Preferences("existing", True, 1)
  let edited =
    step(alerts.Loading, alerts.Loaded(Ok(saved)))
    |> step(alerts.Edit("not valid"))
  step(edited, alerts.Test) |> should.equal(edited)
  let failed =
    step(edited, alerts.Save(True))
    |> step(alerts.Saved(Error(http.OtherError(400, ""))))
  let assert alerts.Ready(previous, "not valid", alerts.Failure(_)) = failed
  previous |> should.equal(saved)
  step(failed, alerts.Test) |> should.equal(failed)
  let changed =
    step(failed, alerts.Edit("new-topic"))
    |> step(alerts.Save(True))
    |> step(alerts.Saved(Ok(Preferences("new-topic", True, 1))))
  let assert alerts.Ready(_, "new-topic", alerts.Testing) =
    step(changed, alerts.Test)
  render(changed) |> string.contains("existing") |> should.be_false
}

pub fn stale_preferences_require_reload_test() {
  let prefs = Preferences("original", False, 7)
  let stale =
    step(alerts.Loading, alerts.Loaded(Ok(prefs)))
    |> step(alerts.Save(True))
    |> step(alerts.Saved(Error(http.OtherError(409, "settings changed"))))
  stale |> should.equal(alerts.Unavailable)
  step(stale, alerts.Load) |> should.equal(alerts.Loading)
}
