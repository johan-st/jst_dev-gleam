import gleam/list
import gleam/option.{None, Some}
import gleam/uri
import gleeunit/should
import routes

@external(javascript, "./routes_test.ffi.mjs", "missing_examples")
fn missing_examples(routes: List(routes.Route)) -> String

@external(javascript, "./routes_test.ffi.mjs", "hardcoded_links")
fn hardcoded_links() -> String

pub fn internal_links_use_typed_destinations_test() {
  hardcoded_links() |> should.equal("")
}

fn parse(path: String) -> routes.Route {
  let assert Ok(uri) = uri.parse(path)
  routes.from_uri(uri)
}

pub fn every_route_and_tab_has_a_shareable_url_test() {
  let assert Ok(missing) = uri.parse("/unknown?x=y")
  let room = "/games/hnefatafl/ABCD2345"
  let board = routes.GameRoom("ABCD2345", _)
  let examples = [
    #(routes.Index, "/"),
    #(routes.Articles, "/articles"),
    #(routes.Article("a b#c?"), "/article/a%20b%23c%3F"),
    #(routes.ArticleEdit("test-id"), "/article/test-id/edit"),
    #(routes.About, "/about"),
    #(routes.DjotDemo, "/djot-demo"),
    #(routes.Games, "/games"),
    #(routes.Hnefatafl, "/games/hnefatafl"),
    #(board(routes.GameLog), room),
    #(board(routes.RoomChat(None)), room <> "?tab=chat"),
    #(board(routes.RoomChat(Some("77"))), room <> "?tab=chat&message=77"),
    #(board(routes.Rules), room <> "?tab=rules"),
    #(board(routes.Computer), room <> "?tab=computer"),
    #(routes.Chat, "/chat"),
    #(routes.ChatRoom("id", None), "/chat/id"),
    #(
      routes.ChatRoom("id", Some("9007199254740993")),
      "/chat/id?message=9007199254740993",
    ),
    #(routes.UrlShortIndex, "/url"),
    #(routes.UrlShortInfo("id"), "/url/id"),
    #(routes.UiComponents(routes.Private), "/ui-components"),
    #(routes.UiComponents(routes.Request), "/ui-components?tab=request"),
    #(routes.UiComponents(routes.ChatExample), "/ui-components?tab=chat"),
    #(routes.UiComponents(routes.Links), "/ui-components?tab=links"),
    #(routes.Notifications(routes.ContactChat), "/push-me"),
    #(routes.Notifications(routes.OneWay), "/push-me?tab=push"),
    #(routes.Profile, "/profile"),
    #(routes.Access(routes.People), "/admin/users?tab=people"),
    #(routes.Access(routes.Invites), "/admin/users?tab=invites"),
    #(routes.Access(routes.Roles), "/admin/users?tab=roles"),
    #(routes.Access(routes.Actions), "/admin/users?tab=actions"),
    #(routes.Join, "/join"),
    #(routes.Debug(None), "/debug"),
    #(routes.Debug(Some("sort=errors")), "/debug?sort=errors"),
    #(routes.Dashboard(None), "/dashboard"),
    #(
      routes.Dashboard(Some("trace_id=a&span_id=b&filter=a%2Bb")),
      "/dashboard?trace_id=a&span_id=b&filter=a%2Bb",
    ),
    #(routes.NotFound(missing), "/unknown?x=y"),
  ]
  missing_examples(list.map(examples, fn(example) { example.0 }))
  |> should.equal("")
  list.each(examples, fn(example) {
    let #(route, path) = example
    routes.to_string(route) |> should.equal(path)
    parse(path) |> should.equal(route)
    routes.to_uri(route) |> routes.from_uri |> should.equal(route)
  })
}

pub fn message_links_keep_the_same_room_and_tab_test() {
  let room = routes.GameRoom("ABCD2345", routes.RoomChat(None))
  let linked = routes.with_message(room, Some("42"))
  routes.to_string(linked)
  |> should.equal("/games/hnefatafl/ABCD2345?tab=chat&message=42")
  routes.message_target(linked) |> should.equal(Some("42"))
  routes.with_message(linked, None) |> should.equal(room)
  let board = routes.GameRoom("ABCD2345", routes.GameLog)
  routes.with_message(board, Some("42")) |> should.equal(board)
}

pub fn old_links_and_invalid_state_are_safe_test() {
  parse("/notifications/")
  |> should.equal(routes.Notifications(routes.ContactChat))
  parse("/join/accept#secret") |> should.equal(routes.Join)
  parse("/chat/id?message=x#join=secret")
  |> should.equal(routes.ChatRoom("id", None))
  parse("/games/hnefatafl/ABCD2345?tab=no&round=-2&move=9#watch=secret")
  |> should.equal(routes.GameRoom("ABCD2345", routes.GameLog))
  parse("/games/hnefatafl/ABCD2345?move=-1&round=2&tab=rules")
  |> should.equal(routes.GameRoom("ABCD2345", routes.Rules))
  routes.is_sub(
    routes.Notifications(routes.ContactChat),
    routes.Notifications(routes.OneWay),
  )
  |> should.be_true
}
