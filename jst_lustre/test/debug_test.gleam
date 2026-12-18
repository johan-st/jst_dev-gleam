import gleam/json
import gleam/string
import gleeunit/should
import lustre/element
import session
import view/page/debug

pub fn phos_needs_an_active_permission_test() {
  debug.phos_panel(session.Pending) |> should.equal([])
  debug.phos_panel(session.Unauthenticated) |> should.equal([])
  let assert Ok(auth) =
    json.parse(
      "{\"subject\":\"viewer\",\"expiresAt\":1900000000,\"permissions\":[]}",
      session.session_decoder(),
    )
  debug.phos_panel(auth) |> should.equal([])
  let assert Ok(viewer) =
    json.parse(
      "{\"subject\":\"viewer\",\"expiresAt\":1900000000,\"permissions\":[\"phos.view\"]}",
      session.session_decoder(),
    )
  let html =
    debug.phos_panel(viewer)
    |> element.fragment
    |> element.to_string
  string.contains(html, "<iframe") |> should.be_true
  string.contains(html, "src=\"/dashboard\"") |> should.be_true
  string.contains(html, "href=\"/dashboard\"") |> should.be_true
  string.contains(html, "target=\"_blank\"") |> should.be_true
  string.contains(html, "rel=\"noopener noreferrer\"") |> should.be_true
  string.contains(html, "viewer") |> should.be_false
}
