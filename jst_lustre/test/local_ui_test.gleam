import article
import chat
import gleam/dict
import gleam/dynamic/decode
import gleam/json
import gleam/list
import gleam/option.{None, Some}
import gleam/set
import gleam/string
import gleeunit/should
import lustre/element
import routes
import session
import sync
import utils/short_url
import view/page
import view/page/chat_room
import view/page/url_index
import view/page/url_list

fn url_actions() {
  let assert Ok(auth) =
    json.parse(
      "{\"subject\":\"tester\",\"expiresAt\":1900000000,\"permissions\":[\"urls.delete\"]}",
      session.session_decoder(),
    )
  url_list.Callbacks(
    auth,
    fn(_) { Nil },
    fn(_, _) { Nil },
    fn(_) { Nil },
    fn(_) { Nil },
    fn(_) { Nil },
    fn() { Nil },
  )
}

pub fn empty_links_stop_loading_after_sync_test() {
  let kv =
    sync.kv_new(
      "urls",
      "url_short",
      None,
      json.string,
      short_url.encoder,
      decode.string,
      short_url.decoder(),
      0,
    )
  let render = fn(state) {
    url_index.view(
      sync.KV(..kv, state:),
      url_actions(),
      element.none(),
      set.new(),
      None,
      None,
    )
    |> element.fragment
    |> element.to_string
  }
  render(sync.Connecting) |> string.contains("Loading URLs") |> should.be_true
  render(sync.InSync) |> string.contains("No short URLs yet") |> should.be_true
  render(sync.InSync) |> string.contains("Loading URLs") |> should.be_false
}

pub fn only_the_selected_link_shows_a_delete_confirmation_test() {
  let url =
    short_url.ShortUrl(
      "one",
      "example",
      "https://example.test",
      "tester",
      0,
      0,
      0,
      True,
    )
  let render = fn(id) {
    url_list.details(url, url_actions(), None, Some(#(id, Nil)))
    |> element.fragment
    |> element.to_string
  }
  render("two") |> string.contains("Delete Short URL") |> should.be_false
  render("one") |> string.contains("Delete Short URL") |> should.be_true
  render("one") |> string.contains("Deactivate") |> should.be_false
  let other = short_url.ShortUrl(..url, created_by: "other")
  let html =
    url_list.details(other, url_actions(), None, Some(#("one", Nil)))
    |> element.fragment
    |> element.to_string
  html |> string.contains("Delete") |> should.be_false
  html |> string.contains("Copy URL") |> should.be_true
}

// The Go response can omit revision zero and an empty body.
const fresh = "{
  \"id\":\"one\", \"author\":\"tester\", \"slug\":\"sample\", \"tags\":[],
  \"published_at\":0, \"title\":\"Draft\", \"leading\":\"\", \"subtitle\":\"\"
}"

pub fn article_omitted_fields_test() {
  let assert Ok(item) = json.parse(fresh, article.decoder())
  item.revision |> should.equal(0)
  item.content |> should.equal("")
  let invalid = string.replace(fresh, "{", "{\"revision\":\"unknown\",")
  let assert Error(_) = json.parse(invalid, article.decoder())
}

fn empty_projections() {
  let articles =
    sync.kv_new(
      "articles",
      "article",
      None,
      json.string,
      article.encoder,
      decode.string,
      article.decoder(),
      0,
    )
  let urls =
    sync.kv_new(
      "urls",
      "url_short",
      None,
      json.string,
      short_url.encoder,
      decode.string,
      short_url.decoder(),
      0,
    )
  #(articles, urls)
}

pub fn protected_links_retain_the_route_when_signed_out_test() {
  let #(articles, urls) = empty_projections()
  let view = fn(route, auth) {
    page.from_route(False, route, auth, articles, urls)
  }
  let tabs = list.map(["people", "invites", "roles", "actions"], routes.Access)
  let links = [
    routes.ArticleEdit("one"),
    routes.UrlShortInfo("one"),
    routes.DjotDemo,
    routes.Profile,
    routes.Dashboard(Some("trace_id=abc")),
    ..tabs
  ]
  list.each(links, fn(route) {
    view(route, session.Pending) |> should.equal(page.Loading(route))
    let prompt = view(route, session.Unauthenticated)
    let assert page.PageError(page.AuthenticationRequired(_, _)) = prompt
    page.to_uri(prompt) |> should.equal(routes.to_uri(route))
  })
  view(routes.Join, session.Unauthenticated) |> should.equal(page.PageJoin)
}

pub fn direct_editor_waits_for_data_and_preserves_input_test() {
  let assert Ok(auth) =
    json.parse(
      "{\"subject\":\"tester\",\"expiresAt\":1900000000,\"permissions\":[\"articles.edit\"]}",
      session.session_decoder(),
    )
  let #(articles, urls) = empty_projections()
  let route = routes.ArticleEdit("one")
  let edit = fn(data) { page.from_route(False, route, auth, data, urls) }
  let detail = routes.UrlShortInfo("one")
  let assert page.Loading(_) =
    page.from_route(False, detail, auth, articles, urls)
  let assert page.PageError(page.Other("Short URL not found.")) =
    page.from_route(
      False,
      detail,
      auth,
      articles,
      sync.KV(..urls, state: sync.InSync),
    )
  let assert page.Loading(_) = edit(articles)
  let assert Ok(item) = json.parse(fresh, article.decoder())
  let put = fn(a) {
    sync.kv_set_data(articles, dict.from_list([#(item.id, a)]))
  }
  let assert page.PageArticleEdit(initial, _) = edit(put(item))
  let assert Some(draft) = initial.draft
  article.draft_title(draft) |> should.equal("Draft")
  let changed =
    article.draft_update(initial, article.draft_set_title(_, "In progress"))
  let assert page.PageArticleEdit(edited, _) = edit(put(changed))
  let assert Some(draft) = edited.draft
  article.draft_title(draft) |> should.equal("In progress")
}

pub fn room_view_only_displays_its_messages_test() {
  let sub =
    sync.sub_new(
      "chat",
      "convo_message.*",
      chat.message_encoder,
      chat.message_decoder(),
      0,
    )
    |> sync.sub_set_data([
      chat.ChatMessage("1", "here", "alice", "First room", 0),
      chat.ChatMessage("2", "elsewhere", "bob", "Other room", 0),
    ])
  let html =
    chat_room.view("here", sub, Some("alice"), "", fn(_) { Nil }, Nil)
    |> element.fragment
    |> element.to_string
  string.contains(html, "First room") |> should.be_true
  string.contains(html, "Other room") |> should.be_false
}
