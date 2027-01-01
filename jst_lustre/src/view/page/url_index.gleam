import gleam/dict
import gleam/option.{type Option, None}
import gleam/set.{type Set}
import lustre/element.{type Element}
import session
import sync
import utils/http
import utils/short_url.{type ShortUrl}
import view/page/url_list.{type Callbacks}
import view/ui

/// Use the same public address in the creation confirmation and clipboard.
pub fn public_link(code: String) -> String {
  "https://u.jst.dev/" <> code
}

pub fn view(
  kv_url kv: sync.KV(String, ShortUrl),
  callbacks cb: Callbacks(msg),
  create_form create_form: Element(msg),
  expanded_urls expanded: Set(String),
  delete_confirmation delete_confirmation: Option(#(String, msg)),
  copy_feedback copy_feedback: option.Option(String),
) -> List(Element(msg)) {
  let list = case
    session.permission_any(cb.auth, ["url.read"]),
    dict.values(kv.data),
    kv.state
  {
    False, _, _ ->
      case session.permission_any(cb.auth, ["url.create"]) {
        True -> element.none()
        False -> ui.help_text("This account can’t manage short links.")
      }
    True, [], sync.InSync -> ui.help_text("No short links yet.")
    True, [], sync.KVError(_) ->
      ui.notice("Unable to load short links.", ui.ColorRed, False, None)
    True, [], _ -> ui.loading("Loading short links…", ui.ColorNeutral)
    True, urls, state ->
      url_list.list(
        urls,
        expanded,
        delete_confirmation,
        copy_feedback,
        url_list.Callbacks(..cb, state:),
      )
  }
  [
    ui.page_title("Short links", "url-shortener-title"),
    create_form,
    ui.content_container([list]),
  ]
}

/// Explain only failures for which the server identifies a specific fix.
pub fn creation_error(error: http.HttpError) -> String {
  case error {
    http.OtherError(409, _) ->
      "That code is taken. Try another or leave it blank."
    http.OtherError(413, _) ->
      "This link is too long. Shorten the destination or the code."
    _ -> "Couldn’t create the link. Try again."
  }
}
