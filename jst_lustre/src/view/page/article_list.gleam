import article.{type Article}
import birl
import gleam/dict
import gleam/list
import gleam/option.{None, Some}
import gleam/order
import gleam/string
import gleam/uri
import lustre/attribute as attr
import lustre/element.{type Element}
import lustre/element/html
import routes
import session
import sync
import view/page/partials/article_partials as parts
import view/ui

pub fn view(
  articles kv: sync.KV(String, Article),
  session sess: session.Session,
  create_article_msg msg_create: msg,
) -> List(Element(msg)) {
  let filtered_articles = case sess {
    session.Unauthenticated ->
      kv.data
      |> dict.values
      |> list.filter(fn(article) {
        case article.published_at {
          Some(_) -> True
          None -> False
        }
      })
    _ ->
      kv.data
      |> dict.values
  }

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

  let header_section = case kv.state {
    _ -> [
      ui.flex_between(
        ui.page_title("Articles", "article-list-title"),
        html.div([attr.class("flex items-center gap-3")], [
          // KV status indicator
          case kv.state {
            sync.NotInitialized ->
              ui.status_badge("Not initialized", ui.ColorNeutral)
            sync.Connecting -> ui.status_badge("Connecting", ui.ColorTeal)
            sync.CatchingUp -> ui.status_badge("Catching up", ui.ColorOrange)
            sync.InSync -> ui.status_badge("In sync", ui.ColorGreen)
            sync.KVError(_) -> ui.status_badge("Error", ui.ColorRed)
          },
          // Action (if permitted)
          case session.permission_any(sess, ["articles.create"]) {
            True ->
              ui.button(
                "Create Article",
                ui.ColorPink,
                ui.ButtonStateNormal,
                msg_create,
              )
            _ -> html.div([], [])
          },
        ]),
      ),
    ]
  }

  let content_section = case articles_elements {
    [] -> [
      ui.empty_state(
        "No articles yet",
          case session.permission_any(sess, ["articles.create"]) {
            True ->
            "Ready to share your thoughts? Create your first article to get started."
            False ->
            "No published articles are available yet. Check back later for new content!"
        },
        None,
      ),
    ]
    _ -> articles_elements
  }

  list.append(header_section, content_section)
}

pub fn view_article_listing(
  articles kv: sync.KV(String, Article),
  session sess: session.Session,
) -> List(Element(msg)) {
  let filtered_articles = case sess {
    session.Unauthenticated ->
      kv.data
      |> dict.values
      |> list.filter(fn(article) {
        case article.published_at {
          Some(_) -> True
          None -> False
        }
      })
    _ ->
      kv.data
      |> dict.values
  }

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
    |> list.map(fn(article) {
      case article {
        article.ArticleV1(
          id: _,
          slug:,
          author: _,
          title: _,
          leading: _,
          subtitle: _,
          content: _,
          draft: _,
          published_at: _,
          revision: _,
          tags:,
        ) -> {
          let article_uri = routes.Article(slug) |> routes.to_uri
          html.article([attr.class("mt-6 group hover:bg-zinc-700/10")], [
            html.a(
              [
                attr.class(
                  "relative group block border-l-8 border-zinc-700 pl-4 hover:border-pink-700 transition-colors duration-150",
                ),
                attr.href(uri.to_string(article_uri)),
              ],
              [
                html.span(
                  [
                    attr.class(
                      "pointer-events-none absolute top-0 left-0 w-6 h-6 border-t border-zinc-700 transition-colors duration-150 group-hover:border-pink-700",
                    ),
                  ],
                  [],
                ),
                html.span(
                  [
                    attr.class(
                      "pointer-events-none absolute bottom-0 left-0 w-6 h-6 border-b border-zinc-700 transition-colors duration-150 group-hover:border-pink-700",
                    ),
                  ],
                  [],
                ),
                html.div([attr.class("flex justify-between gap-4")], [
                  html.div([attr.class("flex flex-col")], [
                    html.h3(
                      [
                        attr.id("article-title-" <> slug),
                        attr.class("article-title"),
                        attr.class("text-xl text-pink-700 font-light pt-4"),
                      ],
                      [html.text(article.title)],
                    ),
                    parts.view_subtitle(article.subtitle, slug),
                  ]),
                  html.div([attr.class("flex flex-col items-end")], [
                    parts.view_publication_status(article),
                    parts.view_author(article.author),
                  ]),
                ]),
                parts.view_simple_paragraph(article.leading),
                html.div([attr.class("flex justify-end mt-2")], [
                  parts.view_article_tags(tags),
                ]),
              ],
            ),
          ])
        }
      }
    })

  let header_section = [
    ui.flex_between(
      ui.page_title("Articles", "article-list-title"),
      html.div([], []),
    ),
  ]

  let content_section = case articles_elements {
    [] -> [
      ui.empty_state(
        "No articles yet",
        "No published articles are available yet. Check back later for new content!",
        None,
      ),
    ]
    _ -> articles_elements
  }

  list.append(header_section, content_section)
}
