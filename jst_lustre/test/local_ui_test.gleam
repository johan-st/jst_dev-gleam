import article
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
import utils/http
import utils/short_url
import view/page
import view/page/url_index
import view/page/url_list

fn url_actions() {
  let assert Ok(auth) =
    json.parse(
      "{\"subject\":\"tester\",\"expiresAt\":1900000000,\"permissions\":[\"url.delete\",\"url.read\"]}",
      session.session_decoder(),
    )
  url_list.Callbacks(
    auth,
    sync.InSync,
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
  render(sync.Connecting) |> string.contains("Loading short links") |> should.be_true
  render(sync.InSync) |> string.contains("No short links yet") |> should.be_true
  render(sync.InSync) |> string.contains("Loading short links") |> should.be_false
}

pub fn cached_links_are_read_only_until_the_feed_recovers_test() {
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
      False,
    )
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
    |> sync.kv_set_data(dict.from_list([#(url.id, url)]))
  let render = fn(state) {
    url_index.view(
      sync.KV(..kv, state:),
      url_actions(),
      element.none(),
      set.from_list([url.id]),
      Some(#(url.id, Nil)),
      None,
    )
    |> element.fragment
    |> element.to_string
  }
  let offline = render(sync.KVError("private upstream error"))
  offline |> string.contains("Live updates stopped") |> should.be_true
  offline |> string.contains("private upstream error") |> should.be_false
  offline |> string.contains(url.short_code) |> should.be_true
  offline |> string.contains("Copy link") |> should.be_true
  offline |> string.contains("Delete") |> should.be_false
  render(sync.CatchingUp) |> string.contains("Delete") |> should.be_false
  let restored = render(sync.InSync)
  restored |> string.contains("Live updates stopped") |> should.be_false
  restored |> string.contains("Delete u.jst.dev/example?") |> should.be_true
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
      False,
    )
  let render = fn(id) {
    url_list.details(url, url_actions(), None, Some(#(id, Nil)))
    |> element.fragment
    |> element.to_string
  }
  render("two") |> string.contains("Delete u.jst.dev/example?") |> should.be_false
  render("one") |> string.contains("Delete u.jst.dev/example?") |> should.be_true
  render("one") |> string.contains("Deactivate") |> should.be_false
  let other = short_url.ShortUrl(..url, created_by: "other")
  let html =
    url_list.details(other, url_actions(), None, Some(#("one", Nil)))
    |> element.fragment
    |> element.to_string
  html |> string.contains("Delete") |> should.be_false
  html |> string.contains("Copy link") |> should.be_true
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
  let tabs =
    list.map(
      [routes.People, routes.Invites, routes.Roles, routes.Actions],
      routes.Access,
    )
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
    let assert page.PageError(page.AuthenticationRequired(requested, _)) =
      prompt
    requested |> should.equal(route)
  })
  view(routes.Join, session.Unauthenticated) |> should.equal(page.PageJoin)
}

pub fn direct_editor_waits_for_data_and_preserves_input_test() {
  let assert Ok(auth) =
    json.parse(
      "{\"subject\":\"tester\",\"expiresAt\":1900000000,\"permissions\":[\"article.edit\"]}",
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

pub fn short_link_errors_offer_specific_fixes_test() {
  url_index.creation_error(http.OtherError(409, "")) |> string.contains("code is taken") |> should.be_true
  url_index.creation_error(http.OtherError(413, "")) |> string.contains("too long") |> should.be_true
  url_index.creation_error(http.Unauthorized) |> string.contains("Try again") |> should.be_true
}
