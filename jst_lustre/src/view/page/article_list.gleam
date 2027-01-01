import article.{type Article}
import birl
import gleam/dict
import gleam/list
import gleam/option.{None, Some}
import gleam/order
import gleam/string
import lustre/element.{type Element}
import session
import sync
import view/page/partials/article_partials as parts
import view/ui

pub fn view(
  articles kv: sync.KV(String, Article),
  session sess: session.Session,
  create_article_msg msg_create: msg,
  owner_field owner_field: Element(msg),
) -> List(Element(msg)) {
  let filtered_articles =
    kv.data
    |> dict.values
    |> list.filter(fn(a) { article.can_view(a, sess) })

  let articles_elements =
    filtered_articles
    |> list.sort(fn(a, b) {
      case a.published_at, b.published_at {
        None, None -> string.compare(a.slug, b.slug)
        None, Some(_) -> order.Lt
        Some(_), None -> order.Gt
        Some(da), Some(db) -> birl.compare(db, da)
      }
    })
    |> list.map(parts.view_article_card)

  let create = case session.permission_any(sess, ["article.create"]) {
    True ->
      ui.button(
        "Create Article",
        ui.ColorPink,
        ui.ButtonStateNormal,
        msg_create,
      )
    False -> element.none()
  }
  let content = case articles_elements, kv.state {
    [], sync.InSync -> [
      ui.help_text(case session.permission_any(sess, ["article.create"]) {
        True -> "No articles yet."
        False -> "No published articles yet."
      }),
    ]
    [], _ -> [ui.loading("Loading articles…", ui.ColorTeal)]
    _, _ -> articles_elements
  }
  [
    ui.flex_between(ui.page_title("Articles", "article-list-title"), create),
    owner_field,
    ..content
  ]
}
