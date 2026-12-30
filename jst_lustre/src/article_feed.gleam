//// A cursor belongs to one authorized index. Only the focused page needs a body.

import article.{type Article}
import gleam/dict.{type Dict}
import gleam/dynamic.{type Dynamic}
import gleam/dynamic/decode
import gleam/json
import gleam/list
import routes
import sync

/// The last applied index cursor and the active document on this socket.
pub type Feed {
  Feed(cursor: String, focus: String, loaded: Dict(String, Int))
}

pub fn new() -> Feed {
  Feed("", "", dict.new())
}

/// Discard all documents and the old revision at an audience boundary.
pub fn reset(kv: sync.KV(String, Article)) -> sync.KV(String, Article) {
  sync.KV(..kv, data: dict.new(), revision: 0, state: sync.Connecting)
}

/// An empty body can be a complete article. Track its revision explicitly.
pub fn loaded(feed: Feed, a: Article) -> Bool {
  dict.get(feed.loaded, a.id) == Ok(a.revision)
}

/// Use a cursor only with the model that has applied all of its changes.
pub fn watch(cursor: String) -> String {
  command("article_watch", [#("cursor", json.string(cursor))])
}

/// The server can skip the body when the tab already holds this revision.
pub fn focus(feed: Feed) -> String {
  let revision = case dict.get(feed.loaded, feed.focus) {
    Ok(revision) -> revision
    Error(_) -> 0
  }
  command("article_focus", [
    #("key", json.string(feed.focus)),
    #("rev", json.int(revision)),
  ])
}

fn command(op: String, fields: List(#(String, json.Json))) -> String {
  json.object([
    #("op", json.string(op)),
    #("target", json.string("article")),
    #("data", json.object(fields)),
  ])
  |> json.to_string
}

/// Resolve the stable document key only after the index has arrived.
pub fn selected(
  route: routes.Route,
  kv: sync.KV(String, Article),
  current: String,
) -> String {
  case route {
    routes.Article(slug) ->
      case dict.get(kv.data, current) {
        Ok(a) if a.slug == slug -> current
        _ ->
          case list.find(dict.values(kv.data), fn(a) { a.slug == slug }) {
            Ok(a) -> a.id
            Error(_) -> ""
          }
      }
    routes.ArticleEdit(id) ->
      case dict.has_key(kv.data, id) {
        True -> id
        False -> ""
      }
    _ -> ""
  }
}

fn marker() -> decode.Decoder(#(String, String)) {
  use key <- decode.optional_field("key", "", decode.string)
  use cursor <- decode.optional_field("cursor", "", decode.string)
  decode.success(#(key, cursor))
}

/// Install a cursor with the update it describes. A detail read carries no
/// cursor. Never acknowledge a partial initial replay or a malformed frame.
pub fn receive(
  feed: Feed,
  kv: sync.KV(String, Article),
  data: Dynamic,
  detail: Bool,
) -> #(Feed, sync.KV(String, Article)) {
  let next = case kv.state {
    sync.KVError(_) -> kv
    _ -> sync.kv_ws_text_message(kv, data).0
  }
  case decode.run(data, marker()), next.state {
    _, sync.KVError(_) -> #(new(), next)
    Error(_), _ -> #(
      new(),
      sync.KV(..kv, state: sync.KVError("Invalid article cursor")),
    )
    Ok(#(key, token)), state -> {
      let feed = case state, token {
        sync.InSync, token if token != "" -> Feed(..feed, cursor: token)
        _, _ -> feed
      }
      case key, dict.get(kv.data, key), dict.get(next.data, key) {
        "", _, _ -> #(feed, next)
        _, Ok(old), Ok(item) if old.revision > item.revision -> #(feed, kv)
        _, _, Ok(item) if detail -> #(
          Feed(..feed, loaded: dict.insert(feed.loaded, key, item.revision)),
          next,
        )
        _, Ok(old), Ok(item) if old.revision == item.revision -> #(
          feed,
          sync.kv_set_data(next, dict.insert(next.data, key, old)),
        )
        _, _, _ -> #(Feed(..feed, loaded: dict.delete(feed.loaded, key)), next)
      }
    }
  }
}
