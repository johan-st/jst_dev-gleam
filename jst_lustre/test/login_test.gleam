import gleam/string
import gleeunit/should
import lustre/element
import view/ui

fn render(username: String, password: String, loading: Bool) -> String {
  ui.login_button_state(username, password, loading)
  |> ui.login_button
  |> element.to_string
}

pub fn incomplete_login_test() {
  render("", "", False) |> string.contains("disabled") |> should.be_true
  render("", "pass", False) |> string.contains("disabled") |> should.be_true
  render("   ", "pass", False) |> string.contains("disabled") |> should.be_true
  render("user", "", False) |> string.contains("disabled") |> should.be_true
}

pub fn login_failure_notice_test() {
  let alert = ui.login_failure_notice(True) |> element.to_string
  alert |> string.contains("role=\"alert\"") |> should.be_true
  alert |> string.contains("Sign-in failed") |> should.be_true
  let reserved = ui.login_failure_notice(False) |> element.to_string
  reserved |> string.contains("class=\"invisible\"") |> should.be_true
  reserved
  |> string.replace("class=\"invisible\"", "role=\"alert\"")
  |> should.equal(alert)
}

pub fn pending_and_retry_test() {
  let pending = render("user", "pass", True)
  pending |> string.contains("Signing in…") |> should.be_true
  pending |> string.contains("aria-busy=\"true\"") |> should.be_true
  pending |> string.contains("disabled") |> should.be_true
  ui.login_button_state("", "", True) |> should.equal(ui.ButtonStatePending)

  let ready = render("user", "pass", False)
  ready |> string.contains("type=\"submit\"") |> should.be_true
  ready |> string.contains("Sign in") |> should.be_true
  ready |> string.contains("disabled") |> should.be_false
  ready |> string.contains("aria-busy") |> should.be_false
}
