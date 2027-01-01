import dashboard/project
import dashboard/protocol as p
import dashboard/spans as raw
import gleam/list
import gleam/option.{Some}
import gleeunit/should

@external(javascript, "./join_ffi.mjs", "fixture")
fn fixture() -> String

const path = "/dashboard?trace_id=aabbccdd00112233aabbccdd00112233&span_id="

/// The caller and handler share a subject but have different roles and services.
pub fn join_frame_test() -> Nil {
  let assert Ok(frame) = raw.parse(fixture())
  let assert Ok(data) = raw.apply(raw.empty(), frame)
  let page = project.page(data, path <> "3333333333333333")
  let assert Some(trace) = page.selected_trace
  trace.service_name |> should.equal("web")
  trace.service_namespace |> should.equal("jst")
  let roles = [
    #("SERVER", "jst", "web"),
    #("CLIENT", "jst", "web"),
    #("SERVER", "jst", "hnefatafl"),
  ]
  trace.rows
  |> list.map(fn(row) {
    #(row.span_kind, row.service_namespace, row.service_name)
  })
  |> should.equal(roles)
  let assert Some(item) = page.selected_item
  item.name |> should.equal("svc.game.hnefatafl.join")
  item.span_kind |> should.equal("SERVER")
  item.service_namespace |> should.equal("jst")
  item.service_name |> should.equal("hnefatafl")
  item.overview
  |> list.contains(p.Attr("service.namespace", "jst"))
  |> should.be_true
  item.ancestry
  |> list.map(fn(a) { #(a.span_kind, a.service_namespace, a.service_name) })
  |> should.equal(roles)
  let assert Some(caller) =
    project.page(data, path <> "2222222222222222").selected_item
  caller.name |> should.equal(item.name)
  caller.span_id |> should.equal(item.parent_span_id)
  caller.span_kind |> should.equal("CLIENT")
  caller.service_name |> should.equal("web")
  let assert [filtered] =
    project.page(data, "/dashboard?service=hnefatafl&service_namespace=jst").traces
  filtered.service_name |> should.equal("web")
  project.page(data, "/dashboard?service=hnefatafl&service_namespace=other").traces
  |> should.equal([])
}
