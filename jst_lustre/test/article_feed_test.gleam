import article.{ArticleV1}
import article_feed
import gleam/dict
import gleam/dynamic/decode
import gleam/json
import gleam/option.{None}
import gleeunit/should
import routes
import sync

fn data(text: String) {
  let assert Ok(frame) = json.parse(text, decode.dynamic)
  frame
}

pub fn metadata_focus_and_resume_test() {
  let a =
    ArticleV1(
      id: "doc",
      slug: "hello",
      revision: 3,
      owner: "owner",
      title: "Welcome",
      author: "a",
      subtitle: "",
      leading: "",
      content: "",
      tags: [],
      published_at: None,
      draft: None,
    )
  let kv =
    sync.kv_new(
      id: "test",
      bucket: "article",
      filter: None,
      encoder_key: json.string,
      encoder_value: article.encoder,
      decoder_key: decode.string,
      decoder_value: article.decoder(),
      start_revision: 0,
    )
  let route = routes.ArticleEdit(a.id)
  let put = fn(article: article.Article, cursor: String) {
    json.object([
      #("op", json.string("put")),
      #("rev", json.int(article.revision)),
      #("key", json.string(article.id)),
      #("cursor", json.string(cursor)),
      #("value", json.string(json.to_string(article.encoder(article)))),
    ])
    |> json.to_string
    |> data
  }
  let #(f, kv) =
    article_feed.receive(article_feed.new(), kv, put(a, "partial"), False)
  f.cursor |> should.equal("")
  article_feed.loaded(f, a) |> should.be_false()
  let ready = data("{\"op\":\"in_sync\",\"rev\":0,\"cursor\":\"epoch.3\"}")
  let #(f, kv) = article_feed.receive(f, kv, ready, False)
  f.cursor |> should.equal("epoch.3")
  article_feed.selected(route, kv, "") |> should.equal("doc")
  article_feed.selected(routes.Article("hello"), kv, "") |> should.equal("doc")
  article_feed.selected(routes.Articles, kv, "") |> should.equal("")
  let body = ArticleV1(..a, content: "document")
  let #(f, kv) =
    article_feed.receive(
      article_feed.Feed(..f, focus: a.id),
      kv,
      put(body, ""),
      True,
    )
  f.cursor |> should.equal("epoch.3")
  article_feed.loaded(f, body) |> should.be_true()
  let newer = ArticleV1(..body, revision: 7, content: "changed")
  let #(f, kv) = article_feed.receive(f, kv, put(newer, "epoch.7"), True)
  f.cursor |> should.equal("epoch.7")
  let #(f, kv) = article_feed.receive(f, kv, put(body, ""), True)
  dict.get(kv.data, "doc") |> should.equal(Ok(newer))
  let metadata = ArticleV1(..newer, content: "")
  let #(f, kv) = article_feed.receive(f, kv, put(metadata, "epoch.7"), False)
  dict.get(kv.data, "doc") |> should.equal(Ok(newer))
  article_feed.loaded(f, newer) |> should.be_true()
  let empty = ArticleV1(..metadata, revision: 8)
  let #(f, kv) = article_feed.receive(f, kv, put(empty, "epoch.8"), False)
  article_feed.loaded(f, empty) |> should.be_false()
  let #(f, kv) = article_feed.receive(f, kv, put(empty, ""), True)
  article_feed.loaded(f, empty) |> should.be_true()
  let deleted =
    data("{\"op\":\"delete\",\"key\":\"doc\",\"rev\":9,\"cursor\":\"epoch.9\"}")
  let #(f, kv) = article_feed.receive(f, kv, deleted, False)
  article_feed.loaded(f, empty) |> should.be_false()
  dict.size(kv.data) |> should.equal(0)
  f.cursor |> should.equal("epoch.9")
  let bad = data("{\"op\":\"in_sync\",\"rev\":0,\"cursor\":17}")
  let #(failed, kv) = article_feed.receive(f, kv, bad, False)
  failed.cursor |> should.equal("")
  let #(still_failed, kv) = article_feed.receive(failed, kv, ready, False)
  still_failed.cursor |> should.equal("")
  let #(recovered, kv) =
    article_feed.receive(failed, article_feed.reset(kv), ready, False)
  recovered.cursor |> should.equal("epoch.3")
  dict.size(kv.data) |> should.equal(0)
}
