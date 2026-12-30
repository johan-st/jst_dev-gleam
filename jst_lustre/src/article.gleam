import birl.{type Time}
import gleam/dynamic/decode
import gleam/http as gleam_http
import gleam/http/request
import gleam/json
import gleam/option.{type Option, None, Some}

// import gleam/order
import gleam/uri.{type Uri}
import lustre/effect.{type Effect}
import session.{type Session, Authenticated}
import utils/http

pub type Article {
  ArticleV1(
    id: String,
    slug: String,
    revision: Int,
    author: String,
    tags: List(String),
    published_at: Option(Time),
    title: String,
    subtitle: String,
    leading: String,
    content: String,
    draft: Option(Draft),
    owner: String,
  )
}

pub fn content(article) {
  case article {
    ArticleV1(
      id: _,
      slug: _,
      revision: _,
      author: _,
      tags: _,
      published_at: _,
      leading: _,
      title: _,
      subtitle: _,
      content:,
      draft: _,
      owner: _,
    ) -> content
  }
}

pub fn get_draft(article) -> Option(Draft) {
  case article {
    ArticleV1(
      id: _,
      slug: _,
      revision: _,
      author: _,
      tags: _,
      published_at: _,
      title: _,
      subtitle: _,
      leading: _,
      content: _,
      draft:,
      owner: _,
    ) -> draft
  }
}

pub fn published_at(article) -> Option(Time) {
  case article {
    ArticleV1(
      id: _,
      slug: _,
      revision: _,
      author: _,
      tags: _,
      published_at:,
      title: _,
      subtitle: _,
      leading: _,
      content: _,
      draft: _,
      owner: _,
    ) -> published_at
  }
}

pub fn to_draft(article: Article) -> Option(Draft) {
  case article {
    ArticleV1(
      id: _,
      slug:,
      revision: _,
      author: _,
      tags: _,
      published_at: _,
      title:,
      subtitle:,
      leading:,
      content:,
      draft: _,
      owner: _,
    ) -> Some(draft_new(slug, title, subtitle, leading, content))
  }
}

pub fn can_view(article: Article, session: Session) -> Bool {
  case published_at(article), session {
    Some(_), _ -> True
    _, Authenticated(_) ->
      session.allowed(session, article.owner, "article.read")
    _, _ -> False
  }
}

pub fn can_edit(article: Article, session: Session) -> Bool {
  session.allowed(session, article.owner, "article.edit")
  && { published_at(article) == None || can_publish(article, session) }
}

pub fn can_delete(_article: Article, session: Session) -> Bool {
  session
  |> session.permission_any(["article.delete"])
}

pub fn can_publish(_article: Article, session: Session) -> Bool {
  session
  |> session.permission_any(["article.publish"])
}

pub fn with_draft(article: Article) -> #(Article, Draft) {
  case article {
    ArticleV1(
      id: _,
      slug: _,
      revision: _,
      author: _,
      tags: _,
      published_at: _,
      title: _,
      subtitle: _,
      leading: _,
      content: _,
      draft: Some(draft),
      owner: _,
    ) -> #(article, draft)
    ArticleV1(
      id: _,
      slug: _,
      revision: _,
      author: _,
      tags: _,
      published_at: _,
      title: _,
      subtitle: _,
      leading: _,
      content: _,
      draft: None,
      owner: _,
    ) -> {
      let draft =
        draft_new(
          article.slug,
          article.title,
          article.subtitle,
          article.leading,
          article.content,
        )
      #(ArticleV1(..article, draft: Some(draft)), draft)
    }
  }
}

// HTTP -------------------------------------------------------------------------

// pub fn article_get(msg, id: String, base_uri: Uri) -> Effect(a) {
//   let request =
//     request.new()
//     |> request.set_method(gleam_http.Get)
//     |> request.set_path("/api/article/" <> id)
//     |> add_base_uri(base_uri)
//   http.send(request, http.expect_json(article_decoder(), msg))
// }

// pub fn article_metadata_get(msg, base_uri: Uri) -> Effect(a) {
//   let request =
//     request.new()
//     |> request.set_method(gleam_http.Get)
//     |> request.set_path("/api/article")
//     |> add_base_uri(base_uri)
//   http.send(request, http.expect_json(metadata_decoder(), msg))
// }

pub fn article_update(msg, article: Article, base_uri: Uri) -> Effect(a) {
  let request =
    request.new()
    |> request.set_method(gleam_http.Put)
    |> request.set_path("/api/article/" <> article.id)
    |> request.set_body(encoder(article) |> json.to_string)
    |> add_base_uri(base_uri)

  http.send(request, http.expect_json(decoder(), msg))
}

pub fn article_create(
  msg,
  article: Article,
  base_uri: Uri,
  owner: String,
) -> Effect(a) {
  let request =
    request.new()
    |> request.set_method(gleam_http.Post)
    |> request.set_path("/api/article")
    |> request.set_query([#("owner", owner)])
    |> request.set_body(encoder(article) |> json.to_string)
    |> add_base_uri(base_uri)

  http.send(request, http.expect_json(decoder(), msg))
}

// pub fn article_update_(msg, article: Article, base_uri: Uri) -> Effect(a) {
//   let request =
//     request.new()
//     |> request.set_method(gleam_http.Put)
//     |> request.set_path("/api/article/" <> article.id)
//     |> request.set_body(article_encoder(article) |> json.to_string)
//     |> add_base_uri(base_uri)

//   http.send(request, http.expect_json(article_decoder(), msg))
// }

pub fn article_delete(msg, id: String, base_uri: Uri) -> Effect(a) {
  let request =
    request.new()
    |> request.set_method(gleam_http.Delete)
    |> request.set_path("/api/article/" <> id)
    |> add_base_uri(base_uri)

  http.send(request, http.expect_text(msg))
}

fn add_base_uri(req, base_uri: Uri) {
  let req = case base_uri.scheme {
    Some("http") -> req |> request.set_scheme(gleam_http.Http)
    Some("https") -> req |> request.set_scheme(gleam_http.Https)
    _ -> req |> request.set_scheme(gleam_http.Https)
  }

  let req =
    base_uri.host
    |> option.map(request.set_host(req, _))
    |> option.unwrap(req)

  let req =
    base_uri.port
    |> option.map(request.set_port(req, _))
    |> option.unwrap(req)

  req
}

// DECODE ----------------------------------------------------------------------

// fn metadata_decoder() -> decode.Decoder(List(Article)) {
//   use articles <- decode.field(
//     "articles",
//     decode.one_of(decode.list(article_decoder()), [decode.success([])]),
//   )
//   decode.success(articles)
// }

pub fn decoder() -> decode.Decoder(Article) {
  use _version <- decode.optional_field("version", 0, decode.int)
  use id <- decode.field("id", decode.string)
  use author <- decode.field("author", decode.string)
  use tags <- decode.field(
    "tags",
    decode.one_of(decode.list(decode.string), [decode.success([])]),
  )
  use published_at <- decode.field(
    "published_at",
    decode.int
      |> decode.map(fn(i) {
        case i {
          0 -> None
          _ -> Some(birl.from_unix_milli(i))
        }
      }),
  )
  use slug <- decode.field("slug", decode.string)
  // Go omits the zero revision on new drafts and empty article bodies.
  use revision <- decode.optional_field("revision", 0, decode.int)
  use title <- decode.field("title", decode.string)
  use leading <- decode.field("leading", decode.string)
  use subtitle <- decode.field("subtitle", decode.string)
  use content <- decode.optional_field("content", "", decode.string)

  use owner <- decode.optional_field("owner", "", decode.string)
  decode.success(ArticleV1(
    owner:,
    id: id,
    author: author,
    tags: tags,
    published_at: published_at,
    slug: slug,
    revision: revision,
    title: title,
    leading: leading,
    subtitle: subtitle,
    content: content,
    draft: None,
  ))
}

// ENCODE ----------------------------------------------------------------------

pub fn encoder(article: Article) -> json.Json {
  case article {
    ArticleV1(
      id:,
      author:,
      tags:,
      published_at:,
      slug:,
      revision:,
      title:,
      subtitle:,
      leading:,
      content:,
      draft: _,
      owner:,
    ) -> {
      let published_at_timestamp =
        published_at
        |> option.map(birl.to_unix_milli)
        |> option.unwrap(0)
        |> json.int

      json.object([
        #("struct_version", json.int(1)),
        #("id", json.string(id)),
        #("owner", json.string(owner)),
        #("revision", json.int(revision)),
        #("slug", json.string(slug)),
        #("title", json.string(title)),
        #("leading", json.string(leading)),
        #("subtitle", json.string(subtitle)),
        #("author", json.string(author)),
        #("published_at", published_at_timestamp),
        #("tags", json.array(tags, json.string)),
        #("content", json.string(content)),
        // #("draft", draft |> draft_encoder),
      ])
    }
  }
}

// Draft ------------------------------------------------------------------------

pub fn draft_update(article: Article, updater: fn(Draft) -> Draft) -> Article {
  case article {
    ArticleV1(_, _, _, _, _, _, _, _, _, _, Some(draft), _) -> {
      ArticleV1(..article, draft: Some(updater(draft)))
    }
    ArticleV1(_, _, _, _, _, _, _, _, _, _, None, _) -> {
      echo "draft_update: not an article with draft"
      article
    }
  }
}

// Utils -----------------------------------------------------------------------

// pub fn list_to_dict(articles: List(Article)) -> Dict(ArticleId, Article) {
//   articles
//   |> list.map(fn(article) { #(article.id, article) })
//   |> dict.from_list
// }

// Placeholders ----------------------------------------------------------------

pub fn loading_article() -> Article {
  ArticleV1(
    id: "-",
    owner: "",
    slug: "placeholder_loading",
    revision: 0,
    author: "fetching articles..",
    tags: [],
    published_at: None,
    title: "fetching articles..",
    subtitle: "articles have not been fetched yet",
    leading: "This is a placeholder article. At the moment, the articles are being fetched from the server.. please wait.",
    content: "loading...",
    draft: None,
  )
}

// fn article_new_placeholder(author: String) -> Article {
//   ArticleV1(
//     id: "-",owner:"",
//     slug: "new_article",
//     revision: 0,
//     author: author,
//     tags: [],
//     published_at: None,
//     title: "New Article",
//     subtitle: "This is a new article",
//     leading: "This is a new article",
//     content: NotInitialized,
//     draft: None,
//   )
// }

// DRAFT -----------------------------------------------------------------------

pub opaque type Draft {
  DraftV1(
    saving: Bool,
    slug: String,
    title: String,
    subtitle: String,
    leading: String,
    content: String,
  )
}

pub fn draft_new(
  slug: String,
  title: String,
  subtitle: String,
  leading: String,
  content: String,
) -> Draft {
  DraftV1(saving: False, slug:, title:, subtitle:, leading:, content:)
}

pub fn draft_is_saving(draft) {
  case draft {
    DraftV1(saving:, slug: _, title: _, subtitle: _, leading: _, content: _) ->
      saving
  }
}

pub fn draft_slug(draft) {
  case draft {
    DraftV1(saving: _, slug:, title: _, subtitle: _, leading: _, content: _) ->
      slug
  }
}

pub fn draft_title(draft) {
  case draft {
    DraftV1(saving: _, slug: _, title:, subtitle: _, leading: _, content: _) ->
      title
  }
}

pub fn draft_subtitle(draft) {
  case draft {
    DraftV1(saving: _, slug: _, title: _, subtitle:, leading: _, content: _) ->
      subtitle
  }
}

pub fn draft_leading(draft) {
  case draft {
    DraftV1(saving: _, slug: _, title: _, subtitle: _, leading:, content: _) ->
      leading
  }
}

pub fn draft_content(draft) {
  case draft {
    DraftV1(saving: _, slug: _, title: _, subtitle: _, leading: _, content:) ->
      content
  }
}

pub fn draft_set_slug(draft, slug) {
  case draft {
    DraftV1(saving, _, title, subtitle, leading, content) ->
      DraftV1(saving, slug, title, subtitle, leading, content)
  }
}

pub fn draft_set_title(draft, title) {
  case draft {
    DraftV1(saving, slug, _, subtitle, leading, content) ->
      DraftV1(saving, slug, title, subtitle, leading, content)
  }
}

pub fn draft_set_subtitle(draft, subtitle) {
  case draft {
    DraftV1(saving, slug, title, _, leading, content) ->
      DraftV1(saving, slug, title, subtitle, leading, content)
  }
}

pub fn draft_set_leading(draft, leading) {
  case draft {
    DraftV1(saving, slug, title, subtitle, _, content) ->
      DraftV1(saving, slug, title, subtitle, leading, content)
  }
}

pub fn draft_set_content(draft, content) {
  case draft {
    DraftV1(saving, slug, title, subtitle, leading, _) ->
      DraftV1(saving, slug, title, subtitle, leading, content)
  }
}

pub fn draft_set_saving(draft, saving) {
  case draft {
    DraftV1(_, slug, title, subtitle, leading, content) ->
      DraftV1(saving, slug, title, subtitle, leading, content)
  }
}
