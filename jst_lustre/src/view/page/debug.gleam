import article.{type Article}
import birl
import chat.{type TimeMsg}
import gleam/dict
import gleam/int
import gleam/list
import gleam/option.{type Option, None, Some}
import gleam/string
import lustre/attribute as attr
import lustre/element.{type Element}
import lustre/element/html
import lustre/event
import routes
import session.{type Session}
import sync
import utils/short_url.{type ShortUrl}
import view/ui

/// Allow the full trace waterfall to fit without widening the diagnostics.
pub fn layout(auth: Session) -> String {
  case session.permission_any(auth, ["phos.view"]) {
    True -> "max-w-[1800px] py-6"
    _ -> "max-w-screen-md py-6 sm:py-8 md:py-10"
  }
}

/// Both Debug and direct links embed the original, protected Phos dashboard.
pub fn phos_frame(auth: Session, query: Option(String)) -> Element(msg) {
  case session.permission_any(auth, ["phos.view"]) {
    False ->
      ui.error_state(
        ui.ErrorPermission,
        "Access unavailable",
        "Your account does not have permission to view Phos traces.",
        None,
      )
    True -> {
      let src = case query {
        Some(query) -> "/dashboard/frame?" <> query
        None -> "/dashboard/frame"
      }
      html.iframe([
        attr.src(src),
        attr.attribute("data-phos", ""),
        attr.title("Phos trace dashboard"),
        attr.class("block h-full w-full border-0 bg-zinc-950"),
      ])
    }
  }
}

/// Remove the frame itself on logout so the live connection closes.
pub fn phos_panel(
  auth: Session,
  initial: Option(String),
  query: Option(String),
) -> List(Element(msg)) {
  case session.permission_any(auth, ["phos.view"]) {
    True -> [
      html.section([attr.id("phos-dashboard"), attr.class("my-6")], [
        html.div([attr.class("mb-3 flex items-center justify-between gap-3")], [
          html.h2([attr.class("text-lg font-semibold")], [
            html.text("Phos traces"),
          ]),
          html.a(
            [
              attr.href(routes.to_string(routes.Dashboard(query))),
              attr.target("_blank"),
              attr.rel("noopener noreferrer"),
              // Keep Modem's document listener from cancelling native navigation.
              event.on("click", fn(click) {
                event.stop_propagation(click)
                Error([])
              }),
              attr.class(
                "text-sm text-teal-300 underline-offset-4 hover:underline",
              ),
            ],
            [html.text("Open in new tab ↗")],
          ),
        ]),
        html.div(
          [
            attr.class(
              "h-[80vh] min-h-[560px] overflow-hidden rounded-lg border border-zinc-700",
            ),
          ],
          [phos_frame(auth, initial)],
        ),
      ]),
    ]
    False -> []
  }
}

pub fn view(
  auth: Session,
  initial: Option(String),
  query: Option(String),
  kv_article: sync.KV(String, Article),
  kv_short_url: sync.KV(String, ShortUrl),
  sub_time: sync.Subscription(TimeMsg),
) -> List(Element(msg)) {
  let header =
    ui.flex_between(
      ui.page_title("Debug", "debug-title"),
      html.div([attr.class("flex flex-wrap items-center gap-3")], [
        // Articles KV status
        case kv_article.state {
          sync.NotInitialized ->
            ui.status_badge("Articles: Not initialized", ui.ColorNeutral)
          sync.Connecting ->
            ui.status_badge("Articles: Connecting", ui.ColorTeal)
          sync.CatchingUp ->
            ui.status_badge("Articles: Catching up", ui.ColorOrange)
          sync.InSync -> ui.status_badge("Articles: In sync", ui.ColorGreen)
          sync.KVError(_) -> ui.status_badge("Articles: Error", ui.ColorRed)
        },
        // Short URL KV status
        case kv_short_url.state {
          sync.NotInitialized ->
            ui.status_badge("URLs: Not initialized", ui.ColorNeutral)
          sync.Connecting -> ui.status_badge("URLs: Connecting", ui.ColorTeal)
          sync.CatchingUp ->
            ui.status_badge("URLs: Catching up", ui.ColorOrange)
          sync.InSync -> ui.status_badge("URLs: In sync", ui.ColorGreen)
          sync.KVError(_) -> ui.status_badge("URLs: Error", ui.ColorRed)
        },
        // Time subscription status
        case sub_time.state {
          sync.NotInitialized ->
            ui.status_badge("Time: Not initialized", ui.ColorNeutral)
          sync.Connecting -> ui.status_badge("Time: Connecting", ui.ColorTeal)
          sync.CatchingUp ->
            ui.status_badge("Time: Catching up", ui.ColorOrange)
          sync.InSync -> ui.status_badge("Time: In sync", ui.ColorGreen)
          sync.KVError(_) -> ui.status_badge("Time: Error", ui.ColorRed)
        },
      ]),
    )

  let total_messages = kv_article.message_count + kv_short_url.message_count
  let total_stats =
    ui.card_with_title("total-stats", "Total Messages", [
      html.div([], [
        html.p([], [
          html.text("Total Messages: " <> { total_messages |> int.to_string }),
        ]),
        html.p([], [
          html.text(
            "Articles Messages: "
            <> { kv_article.message_count |> int.to_string },
          ),
        ]),
        html.p([], [
          html.text(
            "URL Messages: " <> { kv_short_url.message_count |> int.to_string },
          ),
        ]),
        html.p([], [
          html.text(
            "Time Messages: " <> { sub_time.message_count |> int.to_string },
          ),
        ]),
      ]),
    ])

  let article_stats =
    ui.card_with_title("kv-articles", "Articles KV", [
      html.div([], [
        html.p([], [html.text("Bucket: " <> kv_article.bucket)]),
        html.p([], [
          html.text(
            "Items: " <> { kv_article.data |> dict.size |> int.to_string },
          ),
        ]),
        html.p([], [
          html.text("Revision: " <> { kv_article.revision |> int.to_string }),
        ]),
        html.p([], [
          html.text(
            "Messages: " <> { kv_article.message_count |> int.to_string },
          ),
        ]),
      ]),
    ])

  let url_stats =
    ui.card_with_title("kv-shorturls", "Short URLs KV", [
      html.div([], [
        html.p([], [html.text("Bucket: " <> kv_short_url.bucket)]),
        html.p([], [
          html.text(
            "Items: " <> { kv_short_url.data |> dict.size |> int.to_string },
          ),
        ]),
        html.p([], [
          html.text("Revision: " <> { kv_short_url.revision |> int.to_string }),
        ]),
        html.p([], [
          html.text(
            "Messages: " <> { kv_short_url.message_count |> int.to_string },
          ),
        ]),
      ]),
    ])

  let time_stats =
    ui.card_with_title("sub-time", "Time Subscription", [
      html.div([], [
        html.p([], [html.text("Subject: " <> sub_time.subject)]),
        html.p([], [
          html.text("Messages: " <> { sub_time.message_count |> int.to_string }),
        ]),
        html.p([], [
          html.text("Error: " <> { sub_time.error |> option.unwrap("") }),
        ]),
        html.ul(
          [],
          sub_time.data
            |> list.take(5)
            |> list.map(fn(t) {
              html.li([], [
                html.text(
                  t.unix_milli
                  |> birl.from_unix_milli
                  |> birl.to_naive_time_string,
                ),
                html.text(" " <> t.fly_app_name),
                html.text("@" <> t.fly_region |> string.uppercase),
              ])
            }),
        ),
      ]),
    ])

  let diagnostics =
    ui.content_container([
      total_stats,
      article_stats,
      url_stats,
      ui.help_text("The inbox stays connected. Opening a conversation connects its message feed."),
      time_stats,
    ])
  [
    header,
    ..list.append(phos_panel(auth, initial, query), [
      html.div([attr.class("mx-auto max-w-screen-md")], [diagnostics]),
    ])
  ]
}
