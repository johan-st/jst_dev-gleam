import gleam/json
import gleam/option.{None, Some}
import gleam/string
import gleam/uri
import gleeunit/should
import lustre/element
import routes
import session
import view/page/debug

pub fn phos_needs_an_active_permission_test() {
  debug.phos_panel(session.Pending, None, None) |> should.equal([])
  debug.phos_panel(session.Unauthenticated, None, None) |> should.equal([])
  let assert Ok(auth) =
    json.parse(
      "{\"subject\":\"viewer\",\"expiresAt\":1900000000,\"permissions\":[]}",
      session.session_decoder(),
    )
  debug.phos_panel(auth, None, None) |> should.equal([])
  let assert Ok(viewer) =
    json.parse(
      "{\"subject\":\"viewer\",\"expiresAt\":1900000000,\"permissions\":[\"phos.view\"]}",
      session.session_decoder(),
    )
  let html =
    debug.phos_panel(viewer, None, None)
    |> element.fragment
    |> element.to_string
  string.contains(html, "<iframe") |> should.be_true
  string.contains(html, "h-[80vh]") |> should.be_true
  string.contains(html, "src=\"/dashboard/frame\"") |> should.be_true
  string.contains(html, "href=\"/dashboard\"") |> should.be_true
  string.contains(html, "target=\"_blank\"") |> should.be_true
  string.contains(html, "rel=\"noopener noreferrer\"") |> should.be_true
  string.contains(html, "viewer") |> should.be_false
}

pub fn dashboard_link_preserves_filters_and_protects_the_frame_test() {
  let assert Ok(link) = uri.parse("/dashboard?trace_id=abc")
  let assert routes.Dashboard(query) = routes.from_uri(link)
  query |> should.equal(Some("trace_id=abc"))
  routes.to_uri(routes.Dashboard(query)) |> should.equal(link)
  let assert Ok(member) =
    json.parse(
      "{\"subject\":\"member\",\"expiresAt\":1900000000,\"permissions\":[]}",
      session.session_decoder(),
    )
  let denied = debug.phos_frame(member, query) |> element.to_string
  string.contains(denied, "Access unavailable") |> should.be_true
  string.contains(denied, "<iframe") |> should.be_false
  let assert Ok(viewer) =
    json.parse(
      "{\"subject\":\"viewer\",\"expiresAt\":1900000000,\"permissions\":[\"phos.view\"]}",
      session.session_decoder(),
    )
  let html = debug.phos_frame(viewer, query) |> element.to_string
  string.contains(html, "h-full w-full") |> should.be_true
  string.contains(html, "h-[80vh]") |> should.be_false
  string.contains(html, "src=\"/dashboard/frame?trace_id=abc\"")
  |> should.be_true
}
