import birl
import gleam/int
import gleam/list
import gleam/option.{type Option, None, Some}
import gleam/set.{type Set}

import lustre/attribute as attr
import lustre/element.{type Element}
import lustre/element/html

import routes
import session
import sync
import utils/mouse
import utils/short_url.{type ShortUrl}
import view/ui

pub type Callbacks(msg) {
  Callbacks(
    auth: session.Session,
    state: sync.SyncState,
    copy_clicked: fn(String) -> msg,
    toggle_active_clicked: fn(String, Bool) -> msg,
    toggle_expanded: fn(String) -> msg,
    delete_clicked: fn(String) -> msg,
    delete_confirm_clicked: fn(String) -> msg,
    delete_cancel_clicked: fn() -> msg,
  )
}

pub fn list(
  short_urls urls: List(ShortUrl),
  expanded_ids expanded_ids: Set(String),
  delete_confirmation delete_confirmation: Option(#(String, msg)),
  copy_feedback copy_feedback: Option(String),
  cbs cbs: Callbacks(msg),
) -> Element(msg) {
  let items =
    list.map(urls, fn(url) {
      case set.contains(expanded_ids, url.id) {
        True -> expanded_url_card(copy_feedback, cbs, url)
        False -> compact_url_card(copy_feedback, cbs, url)
      }
    })
  ui.card_with_title("urls", "Short links", [
    sync_notice(cbs.state),
    html.ul([attr.class("space-y-2"), attr.role("list")], items),
    show_confirmation(urls, cbs, delete_confirmation),
  ])
}

fn sync_notice(state: sync.SyncState) -> Element(msg) {
  case state {
    sync.InSync -> element.none()
    sync.KVError(_) ->
      html.div([attr.role("alert")], [
        ui.notice(
          "Live updates stopped. These links may be out of date. Reload to reconnect.",
          ui.ColorOrange,
          False,
          None,
        ),
      ])
    _ -> ui.help_text("Updating short links…")
  }
}

fn allowed(cbs: Callbacks(msg), url: ShortUrl, key: String) -> Bool {
  cbs.state == sync.InSync && session.allowed(cbs.auth, url.created_by, key)
}

fn can_toggle(cbs: Callbacks(msg), url: ShortUrl) -> Bool {
  case url.suspended && session.subject(cbs.auth) == Some(url.created_by) {
    True -> False
    False ->
      allowed(cbs, url, case toggle_state(cbs, url) {
        True -> "url.disable"
        False -> "url.restore"
      })
  }
}

fn toggle_state(cbs: Callbacks(msg), url: ShortUrl) -> Bool {
  case session.subject(cbs.auth) == Some(url.created_by) {
    True -> url.is_active
    False -> !url.suspended
  }
}

fn toggle_label(cbs: Callbacks(msg), url: ShortUrl) -> String {
  case
    session.subject(cbs.auth) == Some(url.created_by),
    toggle_state(cbs, url)
  {
    False, True -> "Suspend"
    False, False -> "Release hold"
    True, True -> "Deactivate"
    True, False -> "Activate"
  }
}

fn status(url: ShortUrl, cbs: Callbacks(msg)) -> Element(msg) {
  let #(label, color) = case url.suspended, url.is_active {
    True, _ -> #("Suspended", ui.ColorRed)
    False, True -> #("Active", ui.ColorGreen)
    False, False -> #("Inactive", ui.ColorRed)
  }
  case can_toggle(cbs, url) {
    False -> ui.status_badge(label, color)
    True ->
      ui.status_action(
        label,
        color,
        toggle_label(cbs, url) <> " " <> url.short_code,
        cbs.toggle_active_clicked(url.id, toggle_state(cbs, url)),
      )
  }
}

fn compact_url_card(
  copy_feedback: Option(String),
  cbs: Callbacks(msg),
  url: ShortUrl,
) -> Element(msg) {
  html.li(
    [
      attr.class(
        "bg-zinc-800 border border-zinc-700 rounded-lg transition-colors",
      ),
    ],
    [
      html.div([attr.class("flex items-center justify-between p-4")], [
        html.div([attr.class("flex items-center space-x-4 flex-1 min-w-0")], [
          html.button(
            [
              attr.class(
                "font-mono text-sm font-medium text-zinc-100 hover:text-pink-300 transition-colors cursor-pointer",
              ),
              mouse.on_mouse_down_no_right(cbs.copy_clicked(url.short_code)),
              attr.title("Click to copy short URL"),
            ],
            [
              html.span([attr.class("text-zinc-500")], [html.text("u.jst.dev/")]),
              html.span([attr.class("text-pink-400")], [
                html.text(url.short_code),
              ]),
              case copy_feedback == Some(url.short_code) {
                True ->
                  html.span([attr.class("ml-2 text-green-400 text-xs")], [
                    html.text("✓ Copied!"),
                  ])
                False -> html.div([], [])
              },
            ],
          ),
          html.div(
            [
              attr.class(
                "text-sm text-zinc-400 truncate flex-1 cursor-pointer hover:text-zinc-300 transition-colors",
              ),
              attr.title(url.target_url),
              mouse.on_mouse_down_no_right(cbs.toggle_expanded(url.id)),
            ],
            [
              html.span([attr.class("text-zinc-600")], [html.text("→ ")]),
              html.text(url.target_url),
            ],
          ),
          status(url, cbs),
        ]),
        html.div(
          [
            attr.class(
              "flex items-center space-x-2 ml-4 cursor-pointer hover:text-zinc-300 transition-colors",
            ),
            mouse.on_mouse_down_no_right(cbs.toggle_expanded(url.id)),
          ],
          [html.div([attr.class("text-zinc-500 text-sm")], [html.text("▼")])],
        ),
      ]),
    ],
  )
}

fn expanded_url_card(
  copy_feedback: Option(String),
  cbs: Callbacks(msg),
  url: ShortUrl,
) -> Element(msg) {
  html.li(
    [
      attr.class(
        "bg-zinc-800 border border-zinc-700 rounded-lg transition-colors",
      ),
    ],
    [
      html.div([attr.class("flex items-center justify-between p-4")], [
        html.div([attr.class("flex items-center space-x-4 flex-1 min-w-0")], [
          html.button(
            [
              attr.class(
                "font-mono text-sm font-medium text-zinc-100 hover:text-pink-300 transition-colors cursor-pointer",
              ),
              mouse.on_mouse_down_no_right(cbs.copy_clicked(url.short_code)),
              attr.title("Click to copy short URL"),
            ],
            [
              html.span([attr.class("text-zinc-500")], [html.text("u.jst.dev/")]),
              html.span([attr.class("text-pink-400")], [
                html.text(url.short_code),
              ]),
              case copy_feedback == Some(url.short_code) {
                True ->
                  html.span([attr.class("ml-2 text-green-400 text-xs")], [
                    html.text("✓ Copied!"),
                  ])
                False -> html.div([], [])
              },
            ],
          ),
          html.div([attr.class("text-sm text-zinc-400 truncate flex-1")], [
            html.span([attr.class("text-zinc-600")], [html.text("→ ")]),
            html.text(url.target_url),
          ]),
          status(url, cbs),
        ]),
        html.div(
          [
            attr.class(
              "flex items-center space-x-2 ml-4 cursor-pointer hover:text-zinc-300 transition-colors",
            ),
            mouse.on_mouse_down_no_right(cbs.toggle_expanded(url.id)),
          ],
          [html.div([attr.class("text-zinc-500 text-sm")], [html.text("▲")])],
        ),
      ]),
      html.div([attr.class("px-4 pb-4")], [
        html.div([attr.class("mb-4 pt-2 border-t border-zinc-700")], [
          html.div([attr.class("text-sm text-zinc-500 mb-2")], [
            html.text("Target URL:"),
          ]),
          html.div(
            [
              attr.class(
                "text-zinc-300 break-all bg-zinc-900 rounded px-3 py-2 text-sm cursor-pointer hover:bg-zinc-850 transition-colors",
              ),
              attr.title(url.target_url <> " (click to collapse)"),
              mouse.on_mouse_down_no_right(cbs.toggle_expanded(url.id)),
            ],
            [html.text(url.target_url)],
          ),
        ]),
        html.div([attr.class("space-y-3 text-sm mb-4")], [
          meta_row("Owner", url.created_by),
          ui.button_link(
            "Link details",
            routes.to_string(routes.UrlShortInfo(url.id)),
            ui.ColorTeal,
            False,
          ),
          meta_row("Access Count:", int.to_string(url.access_count)),
          meta_row(
            "Created:",
            birl.from_unix_milli(url.created_at * 1000)
              |> birl.to_naive_date_string,
          ),
          meta_row(
            "Updated:",
            birl.from_unix_milli(url.updated_at * 1000)
              |> birl.to_naive_date_string,
          ),
        ]),
        link_actions(url, cbs, copy_feedback, "Delete"),
      ]),
    ],
  )
}

fn link_actions(
  url: ShortUrl,
  cbs: Callbacks(msg),
  copy_feedback: Option(String),
  delete_label: String,
) -> Element(msg) {
  html.div([attr.class("flex flex-wrap gap-3")], [
    ui.button_on_click(
      case copy_feedback == Some(url.short_code) {
        True -> "Copied!"
        False -> "Copy link"
      },
      ui.ColorTeal,
      ui.ButtonStateNormal,
      cbs.copy_clicked(url.short_code),
    ),
    case can_toggle(cbs, url) {
      False -> element.none()
      True ->
        ui.button_on_click(
          toggle_label(cbs, url),
          case toggle_state(cbs, url) {
            True -> ui.ColorOrange
            False -> ui.ColorTeal
          },
          ui.ButtonStateNormal,
          cbs.toggle_active_clicked(url.id, toggle_state(cbs, url)),
        )
    },
    case !url.suspended && allowed(cbs, url, "url.delete") {
      False -> element.none()
      True ->
        ui.button_on_click(
          delete_label,
          ui.ColorRed,
          ui.ButtonStateNormal,
          cbs.delete_clicked(url.id),
        )
    },
  ])
}

/// Show a bookmarked link with the same actions and confirmation as the list.
pub fn details(
  url: ShortUrl,
  cbs: Callbacks(msg),
  copy_feedback: Option(String),
  confirmation: Option(#(String, msg)),
) -> List(Element(msg)) {
  [
    ui.page_title("Short link", "url-info"),
    ui.button_link(
      "Back to short links",
      routes.to_string(routes.UrlShortIndex),
      ui.ColorTeal,
      False,
    ),
    ui.card_with_title("url-details", "Link details", [
      sync_notice(cbs.state),
      ui.content_container([
        ui.help_text("Short code · " <> url.short_code),
        ui.help_text("Target URL · " <> url.target_url),
        ui.help_text("Owner · " <> url.created_by),
        ui.help_text(
          "Created · "
          <> birl.to_naive_date_string(birl.from_unix(url.created_at)),
        ),
        ui.help_text(
          "Updated · "
          <> birl.to_naive_date_string(birl.from_unix(url.updated_at)),
        ),
        ui.help_text("Access count · " <> int.to_string(url.access_count)),
        case url.suspended, url.is_active {
          True, _ -> ui.status_badge("Suspended", ui.ColorRed)
          False, True -> ui.status_badge("Active", ui.ColorGreen)
          False, False -> ui.status_badge("Inactive", ui.ColorRed)
        },
        link_actions(url, cbs, copy_feedback, "Delete link"),
      ]),
    ]),
    show_confirmation([url], cbs, confirmation),
  ]
}

fn show_confirmation(
  urls: List(ShortUrl),
  cbs: Callbacks(msg),
  pending: Option(#(String, msg)),
) -> Element(msg) {
  case pending {
    None -> element.none()
    Some(#(id, _)) ->
      case
        list.find(urls, fn(url) {
          url.id == id && !url.suspended && allowed(cbs, url, "url.delete")
        })
      {
        Ok(url) -> delete_confirmation_modal(url, cbs)
        Error(_) -> element.none()
      }
  }
}

fn delete_confirmation_modal(url: ShortUrl, cbs: Callbacks(msg)) -> Element(msg) {
  let url_to_delete = url.short_code

  html.div([], [
    ui.modal_backdrop(cbs.delete_cancel_clicked()),
    ui.modal(
      "Delete u.jst.dev/" <> url_to_delete <> "?",
      [
        ui.help_text("This can’t be undone. Someone else could reuse this code to redirect anyone who follows the old link."),
        case session.subject(cbs.auth) == Some(url.created_by) && url.is_active && can_toggle(cbs, url) {
          True -> ui.help_text("Deactivate the link to keep the code.")
          False -> element.none()
        },
      ],
      [
        ui.button_on_click(
          "Cancel",
          ui.ColorTeal,
          ui.ButtonStateNormal,
          cbs.delete_cancel_clicked(),
        ),
        ui.button_on_click(
          "Delete",
          ui.ColorRed,
          ui.ButtonStateNormal,
          cbs.delete_confirm_clicked(url.id),
        ),
      ],
      cbs.delete_cancel_clicked(),
    ),
  ])
}

fn meta_row(label: String, value: String) -> Element(msg) {
  html.div([attr.class("flex justify-between items-center")], [
    html.span([attr.class("text-zinc-500 shrink-0")], [html.text(label)]),
    html.span([attr.class("text-zinc-300 truncate ml-2")], [html.text(value)]),
  ])
}
