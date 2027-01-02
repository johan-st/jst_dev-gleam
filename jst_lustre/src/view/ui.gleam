import gleam/dynamic.{type Dynamic}
import gleam/dynamic/decode
import gleam/int
import gleam/list
import gleam/option.{type Option, None, Some}
import gleam/string
import lustre/attribute as attr
import lustre/element.{type Element, none as element_none}
import lustre/element/html
import lustre/element/svg
import lustre/event
import routes.{type Route}
import utils/mouse

// TYPES ---------------------------------------------------------------------

pub type Color {
  ColorNeutral
  ColorPink
  ColorTeal
  ColorOrange
  ColorRed
  ColorGreen
}

pub type Style {
  Subtle(Color)
  Accent(Color, Color)
}

// LOADING STATES ------------------------------------------------------------

pub fn loading(text: String, color: Color) -> Element(msg) {
  let base_classes = case color {
    ColorNeutral -> "text-zinc-400 bg-zinc-500/10 sheen-neutral"
    ColorPink -> "text-pink-400 bg-pink-500/10 sheen-pink"
    ColorTeal -> "text-teal-400 bg-teal-500/10 sheen-teal"
    ColorOrange -> "text-orange-400 bg-orange-500/10 sheen-orange"
    ColorRed -> "text-red-400 bg-red-500/10 sheen-red"
    ColorGreen -> "text-green-400 bg-green-500/10 sheen-green"
  }

  html.div(
    [
      attr.class(
        "inline-flex items-center justify-center text-center  overflow-hidden relative px-4 py-2 text-sm "
        <> base_classes,
      ),
      attr.attribute("aria-label", text),
      attr.attribute("role", "status"),
    ],
    [html.text(text)],
  )
}

/// Loading indicator bar with sheen effect like pending buttons
pub fn loading_bar(color: Color) -> Element(msg) {
  let bar_classes = case color {
    ColorNeutral -> "bg-zinc-500/20 sheen-neutral"
    ColorPink -> "bg-pink-500/20 sheen-pink"
    ColorTeal -> "bg-teal-500/20 sheen-teal"
    ColorOrange -> "bg-orange-500/20 sheen-orange"
    ColorRed -> "bg-red-500/20 sheen-red"
    ColorGreen -> "bg-green-500/20 sheen-green"
  }

  html.div([attr.class("w-full bg-zinc-800 h-2 mb-4 overflow-hidden")], [
    html.div(
      [attr.class("h-full relative overflow-hidden " <> bar_classes)],
      [],
    ),
  ])
}

/// Full loading state with text, message, and optional subtitle
pub fn loading_state(
  message: String,
  subtitle: Option(String),
  color: Color,
) -> Element(msg) {
  html.div([attr.class("flex items-center justify-center py-12 md:py-16")], [
    html.div(
      [attr.class("flex flex-col items-center space-y-6 text-center max-w-md")],
      [
        loading(message, color),
        case subtitle {
          Some(sub) ->
            html.p([attr.class("text-zinc-500 text-sm")], [html.text(sub)])
          None -> element_none()
        },
      ],
    ),
  ])
}

/// Show the short revision and deployment version, with the full hash on hover.
pub fn release_details(build: String, version: String) -> Element(msg) {
  html.div(
    [
      attr.class(
        "flex flex-wrap justify-between gap-x-4 gap-y-1 font-mono text-xs text-zinc-400",
      ),
    ],
    [
      html.span([], [
        html.text("Build "),
        html.code([attr.title(build), attr.class("text-zinc-300")], [
          html.text(string.slice(build, 0, 7)),
        ]),
      ]),
      html.span([], [
        html.text("Deployment "),
        html.code([attr.class("text-zinc-300")], [html.text(version)]),
      ]),
    ],
  )
}

// PAGE HEADERS ---------------------------------------------------------------

const title_style = "bg-gradient-to-tr from-pink-800 via-pink-700 to-pink-500 bg-clip-text text-transparent text-3xl sm:text-4xl md:text-5xl font-light leading-tight [overflow-wrap:anywhere]"

/// Render a full page heading with optional supporting text.
pub fn page_header(title: String, subtitle: Option(String)) -> Element(msg) {
  html.header([attr.class("py-12 md:py-16")], [
    html.h1([attr.class(title_style <> " mb-4")], [html.text(title)]),
    case subtitle {
      Some(sub) ->
        html.p([attr.class("text-lg text-zinc-400 font-light italic mb-8")], [
          html.text(sub),
        ])
      None -> element_none()
    },
  ])
}

/// Use the same wrapping heading inside compact layouts and article previews.
pub fn page_title(title: String, id: String) -> Element(msg) {
  html.h1([attr.id(id), attr.class(title_style <> " mb-4")], [html.text(title)])
}

/// Keep page context aligned with the title at all viewport widths.
pub fn context_heading(
  parent: String,
  route: Route,
  title: String,
  id: String,
  context: Element(msg),
) -> Element(msg) {
  html.header([attr.class("mb-4")], [
    html.a(
      [
        attr.href(routes.to_string(route)),
        attr.class(
          "inline-flex items-center min-h-7 text-sm text-pink-500 hover:text-pink-400 underline decoration-pink-500/30 underline-offset-2 focus-visible:text-pink-400",
        ),
      ],
      [html.text("‹ " <> parent)],
    ),
    html.div([attr.class("flex items-center justify-between gap-2")], [
      html.h1([attr.id(id), attr.class(title_style)], [html.text(title)]),
      context,
    ]),
  ])
}

// ERROR STATES ---------------------------------------------------------------

pub type ErrorType {
  ErrorNetwork
  ErrorNotFound
  ErrorPermission
  ErrorGeneric
}

pub fn error_state(
  error_type: ErrorType,
  title: String,
  message: String,
  retry_action: Option(msg),
) -> Element(msg) {
  let action = case retry_action {
    Some(retry) -> button("Try Again", ColorTeal, ButtonStateNormal, retry)
    None -> element_none()
  }
  error_panel(error_type, title, message, action)
}

/// Let a visitor sign in without losing the requested page.
pub fn sign_in_required(action: String, sign_in: msg) -> Element(msg) {
  error_panel(
    ErrorPermission,
    "Sign in required",
    "Sign in to " <> action <> ".",
    button_on_click("Sign in", ColorTeal, ButtonStateNormal, sign_in),
  )
}

fn error_panel(error_type, title, message, action) {
  let icon = case error_type {
    ErrorNetwork -> "🌐"
    ErrorNotFound -> "🔍"
    ErrorPermission -> "🔒"
    ErrorGeneric -> "⚠️"
  }

  html.div([attr.class("py-12 md:py-16 text-center")], [
    html.div([attr.class("max-w-md mx-auto space-y-6")], [
      html.div([attr.class("text-6xl mb-6")], [html.text(icon)]),
      html.h3([attr.class("text-2xl font-light text-zinc-200 mb-4")], [
        html.text(title),
      ]),
      html.p([attr.class("text-zinc-400 text-lg mb-8")], [html.text(message)]),
      action,
    ]),
  ])
}

// BUTTONS --------------------------------------------------------------------

pub type ButtonState {
  ButtonStateNormal
  ButtonStatePending
  ButtonStateDisabled
}

/// Menu-style button for dropdowns and navigation
pub fn button_menu(
  text: String,
  variant: Color,
  state: ButtonState,
  onclick: msg,
) -> Element(msg) {
  button_menu_custom([html.text(text)], variant, state, onclick)
}

fn menu_style(variant: Color, state: ButtonState) -> attr.Attribute(msg) {
  let tailwind_classes = case variant, state {
    ColorNeutral, ButtonStateNormal ->
      "text-zinc-400 border-zinc-600 hover:bg-zinc-950/50 hover:text-zinc-300 hover:border-zinc-400 cursor-pointer"
    ColorNeutral, ButtonStatePending ->
      "text-zinc-400 border-zinc-600 opacity-70 cursor-wait sheen-neutral overflow-hidden relative"
    ColorNeutral, ButtonStateDisabled ->
      "text-zinc-400 border-zinc-600 opacity-50 cursor-not-allowed"

    ColorPink, ButtonStateNormal ->
      "text-pink-400 border-pink-600 hover:bg-pink-950/50 hover:text-pink-300 hover:border-pink-400 cursor-pointer"
    ColorPink, ButtonStatePending ->
      "text-pink-400 border-pink-600 opacity-70 cursor-wait sheen-pink overflow-hidden relative"
    ColorPink, ButtonStateDisabled ->
      "text-zinc-400 border-zinc-600 opacity-50 cursor-not-allowed"

    ColorTeal, ButtonStateNormal ->
      "text-teal-400 border-teal-600 hover:bg-teal-950/50 hover:text-teal-300 hover:border-teal-400 cursor-pointer"
    ColorTeal, ButtonStatePending ->
      "text-teal-400 border-teal-600 opacity-70 cursor-wait sheen-teal overflow-hidden relative"
    ColorTeal, ButtonStateDisabled ->
      "text-zinc-400 border-zinc-600 opacity-50 cursor-not-allowed"

    ColorOrange, ButtonStateNormal ->
      "text-orange-400 border-orange-600 hover:bg-orange-950/50 hover:text-orange-300 hover:border-orange-400 cursor-pointer"
    ColorOrange, ButtonStatePending ->
      "text-orange-400 border-orange-600  opacity-70 cursor-wait sheen-orange overflow-hidden relative"
    ColorOrange, ButtonStateDisabled ->
      "text-zinc-400 border-zinc-600 opacity-50 cursor-not-allowed"

    ColorRed, ButtonStateNormal ->
      "text-red-400 border-red-600 hover:bg-red-950/50 hover:text-red-300 hover:border-red-400 cursor-pointer"
    ColorRed, ButtonStatePending ->
      "text-red-400 border-red-600 opacity-70 cursor-wait sheen-red overflow-hidden relative"
    ColorRed, ButtonStateDisabled ->
      "text-zinc-400 border-zinc-600 opacity-50 cursor-not-allowed"

    ColorGreen, ButtonStateNormal ->
      "text-green-400 border-green-600 hover:bg-green-950/50 hover:text-green-300 hover:border-green-400"
    ColorGreen, ButtonStatePending ->
      "text-green-400 border-green-600 opacity-70 cursor-wait sheen-green overflow-hidden relative"
    ColorGreen, ButtonStateDisabled ->
      "text-zinc-400 border-zinc-600 opacity-50 cursor-not-allowed"
  }

  attr.class(
    "block w-full text-left px-4 py-3 sm:py-2 text-sm transition-colors duration-200 border-l-2 -left-[1px] relative min-h-[44px] "
    <> tailwind_classes,
  )
}

/// Internal link with the same appearance as a menu action.
pub fn menu_link(text: String, variant: Color, route: Route) -> Element(msg) {
  html.a(
    [menu_style(variant, ButtonStateNormal), attr.href(routes.to_string(route))],
    [html.text(text)],
  )
}

/// Menu button with custom content (e.g., icons)
pub fn button_menu_custom(
  content: List(Element(msg)),
  variant: Color,
  state: ButtonState,
  onclick: msg,
) -> Element(msg) {
  html.button(
    [
      menu_style(variant, state),
      attr.disabled(state != ButtonStateNormal),
      mouse.on_mouse_down_no_right(onclick),
      mouse.keyboard_click(onclick),
    ],
    content,
  )
}

/// Consistent button for actions with mouse_down events
pub fn button(
  text: String,
  variant: Color,
  state: ButtonState,
  onmousedown: msg,
) -> Element(msg) {
  render_button(html.text(text), variant, state, [
    mouse.on_mouse_down_no_right(onmousedown),
    attr.type_("button"),
  ])
}

/// A standard action activated by a click, including keyboard activation.
pub fn button_on_click(
  text: String,
  variant: Color,
  state: ButtonState,
  onclick: msg,
) -> Element(msg) {
  render_button(html.text(text), variant, state, [
    event.on_click(onclick),
    attr.type_("button"),
  ])
}

/// Keep the submit guard and the sign-in button in sync.
pub fn login_button_state(
  username: String,
  password: String,
  loading: Bool,
) -> ButtonState {
  case loading, string.trim(username), password {
    True, _, _ -> ButtonStatePending
    False, "", _ | False, _, "" -> ButtonStateDisabled
    False, _, _ -> ButtonStateNormal
  }
}

/// Reserve the full wrapped message height even before a sign-in fails.
pub fn login_failure_notice(failed: Bool) -> Element(msg) {
  let attributes = case failed {
    False -> [attr.class("invisible")]
    True -> [attr.attribute("role", "alert")]
  }
  html.div(attributes, [
    notice(
      "Sign-in failed. Check your username and password and try again.",
      ColorRed,
      False,
      None,
    ),
  ])
}

/// Submit the enclosing sign-in form by click or Enter.
pub fn login_button(state: ButtonState) -> Element(msg) {
  let busy = case state {
    ButtonStatePending -> attr.attribute("aria-busy", "true")
    _ -> attr.none()
  }
  // Both labels size the same grid cell so Cancel stays put during submission.
  let pending = state == ButtonStatePending
  let label =
    html.span([attr.class("grid")], [
      login_label("Sign in", !pending),
      login_label("Signing in…", pending),
    ])
  render_button(label, ColorTeal, state, [busy, attr.type_("submit")])
}

fn login_label(text: String, visible: Bool) -> Element(msg) {
  let visibility = case visible {
    True -> attr.none()
    False -> attr.class("invisible")
  }
  html.span([attr.class("col-start-1 row-start-1"), visibility], [
    html.text(text),
  ])
}

fn button_colors(variant: Color, state: ButtonState) -> String {
  case variant, state {
    ColorNeutral, ButtonStateNormal ->
      "text-zinc-400 border-zinc-600 bg-zinc-500/10 hover:bg-zinc-950/50 hover:text-zinc-300 hover:border-zinc-400 cursor-pointer"
    ColorNeutral, ButtonStatePending ->
      "text-zinc-400 border-zinc-600 bg-zinc-500/10 opacity-70 cursor-wait sheen-neutral overflow-hidden relative"
    ColorNeutral, ButtonStateDisabled ->
      "text-zinc-400 border-zinc-600 bg-zinc-500/10 opacity-50 cursor-not-allowed"

    ColorPink, ButtonStateNormal ->
      "text-pink-400 border-pink-600 bg-pink-500/10 hover:bg-pink-950/50 hover:text-pink-300 hover:border-pink-400 cursor-pointer"
    ColorPink, ButtonStatePending ->
      "text-pink-400 border-pink-600 bg-pink-500/10 opacity-70 cursor-wait sheen-pink overflow-hidden relative"
    ColorPink, ButtonStateDisabled ->
      "text-zinc-400 border-zinc-600 bg-zinc-500/10 opacity-50 cursor-not-allowed"

    ColorTeal, ButtonStateNormal ->
      "text-teal-400 border-teal-600 bg-teal-500/10 hover:bg-teal-950/50 hover:text-teal-300 hover:border-teal-400 cursor-pointer"
    ColorTeal, ButtonStatePending ->
      "text-teal-400 border-teal-600 bg-teal-500/10 opacity-70 cursor-wait sheen-teal overflow-hidden relative"
    ColorTeal, ButtonStateDisabled ->
      "text-zinc-400 border-zinc-600 bg-zinc-500/10 opacity-50 cursor-not-allowed"

    ColorOrange, ButtonStateNormal ->
      "text-orange-400 border-orange-600 bg-orange-500/10 hover:bg-orange-950/50 hover:text-orange-300 hover:border-orange-400 cursor-pointer"
    ColorOrange, ButtonStatePending ->
      "text-orange-400 border-orange-600 bg-orange-500/10 opacity-70 cursor-wait sheen-orange overflow-hidden relative"
    ColorOrange, ButtonStateDisabled ->
      "text-zinc-400 border-zinc-600 bg-zinc-500/10 opacity-50 cursor-not-allowed"

    ColorRed, ButtonStateNormal ->
      "text-red-400 border-red-600 bg-red-500/10 hover:bg-red-950/50 hover:text-red-300 hover:border-red-400 cursor-pointer"
    ColorRed, ButtonStatePending ->
      "text-red-400 border-red-600 bg-red-500/10 opacity-70 cursor-wait sheen-red overflow-hidden relative"
    ColorRed, ButtonStateDisabled ->
      "text-zinc-400 border-zinc-600 bg-zinc-500/10 opacity-50 cursor-not-allowed"

    ColorGreen, ButtonStateNormal ->
      "text-green-400 border-green-600 bg-green-500/10 hover:bg-green-950/50 hover:text-green-300 hover:border-green-400 cursor-pointer"
    ColorGreen, ButtonStatePending ->
      "text-green-400 border-green-600 bg-green-500/10 opacity-70 cursor-wait sheen-green overflow-hidden relative"
    ColorGreen, ButtonStateDisabled ->
      "text-zinc-400 border-zinc-600 bg-zinc-500/10 opacity-50 cursor-not-allowed"
  }
}

fn button_style(variant: Color, state: ButtonState) -> String {
  "px-4 py-3 sm:py-2 border-l-4 transition-colors duration-200 min-w-24 min-h-[44px] "
  <> button_colors(variant, state)
}

fn render_button(
  label: Element(msg),
  variant: Color,
  state: ButtonState,
  attributes: List(attr.Attribute(msg)),
) -> Element(msg) {
  html.button(
    [
      attr.class(button_style(variant, state)),
      attr.disabled(state != ButtonStateNormal),
      ..attributes
    ],
    [label],
  )
}

/// Native form submission with the same states as a Lustre action.
pub fn submit(text: String, color: Color, state: ButtonState) -> Element(msg) {
  render_button(html.text(text), color, state, [attr.type_("submit")])
}

/// An internal link styled as an action, with an optional current-page marker.
pub fn button_link(
  text: String,
  route: Route,
  color: Color,
  current: Bool,
) -> Element(msg) {
  html.a(
    [
      attr.class(
        "inline-flex items-center justify-center "
        <> button_style(color, ButtonStateNormal),
      ),
      attr.href(routes.to_string(route)),
      case current {
        True -> attr.attribute("aria-current", "page")
        False -> attr.none()
      },
    ],
    [html.text(text)],
  )
}

// FORMS ----------------------------------------------------------------------

/// Handle keyboard and pointer submission with a single Lustre action.
pub fn action_form(submit: msg, content: List(Element(msg))) -> Element(msg) {
  html.form([event.on_submit(submit), attr.method("post")], content)
}

/// Submit the model's values through Lustre, retaining native validation and Enter.
pub fn post_form(
  action: String,
  fields: List(#(String, String)),
  submit: msg,
  content: List(Element(msg)),
) -> Element(msg) {
  let hidden =
    list.map(fields, fn(pair) {
      let #(name, value) = pair
      html.input([attr.type_("hidden"), attr.name(name), attr.value(value)])
    })
  html.form(
    [attr.method("post"), attr.action(action), event.on_submit(submit)],
    list.append(hidden, content),
  )
}

pub fn form_input(
  label label: String,
  value value: String,
  placeholder placeholder: String,
  input_type input_type: String,
  required required: Bool,
  error error: Option(String),
  oninput oninput: fn(String) -> msg,
) -> Element(msg) {
  form_input_with_focus(
    label,
    value,
    placeholder,
    input_type,
    required,
    error,
    oninput,
    None,
  )
}

pub fn form_input_with_focus(
  label label: String,
  value value: String,
  placeholder placeholder: String,
  input_type input_type: String,
  required required: Bool,
  error error: Option(String),
  oninput oninput: fn(String) -> msg,
  focus_id focus_id: Option(String),
) -> Element(msg) {
  input_field(label, focus_id, required, error, [
    attr.type_(input_type),
    attr.value(value),
    attr.placeholder(placeholder),
    event.on_input(oninput),
  ])
}

fn field_colors(error: Option(String)) -> String {
  "w-full bg-zinc-800 border-l-2 border-r border-t border-b border-zinc-600 text-zinc-100 placeholder-zinc-500 transition-all duration-300 ease-out outline-none focus:ring-2 "
  <> case error {
    Some(_) ->
      "border-l-red-500 focus:border-l-red-400 focus:bg-red-500/5 focus:ring-red-400/30"
    None ->
      "border-l-teal-600 focus:border-l-teal-400 focus:bg-teal-500/5 focus:ring-teal-400/30"
  }
}

fn field_style(error: Option(String)) -> attr.Attribute(msg) {
  attr.class("px-4 py-4 sm:py-3 " <> field_colors(error))
}

fn field(
  label: String,
  id: Option(String),
  required: Bool,
  control: Element(msg),
  error: Option(String),
) -> Element(msg) {
  html.div([attr.class("mb-6")], [
    html.label(
      [
        attr.class("block text-sm font-semibold text-zinc-300 mb-3"),
        case id {
          Some(id) -> attr.for(id)
          None -> attr.none()
        },
      ],
      [
        html.text(label),
        case required {
          True -> html.span([attr.class("text-red-400 ml-1")], [html.text("*")])
          False -> element_none()
        },
      ],
    ),
    control,
    case error {
      Some(error_msg) ->
        html.p(
          [
            attr.class("text-red-400 text-sm mt-2 flex items-center gap-1"),
            attr.attribute("aria-live", "polite"),
            case id {
              Some(id) -> attr.id(id <> "-error")
              None -> attr.none()
            },
          ],
          [
            html.span([attr.class("text-red-400")], [html.text("⚠ ")]),
            html.text(error_msg),
          ],
        )
      None -> element_none()
    },
  ])
}

fn input_field(
  label: String,
  id: Option(String),
  required: Bool,
  error: Option(String),
  attributes: List(attr.Attribute(msg)),
) -> Element(msg) {
  let identifier = case id {
    Some(id) -> attr.id(id)
    None -> attr.attribute("aria-label", label)
  }
  let attributes = case id, error {
    Some(id), Some(_) -> [
      attr.attribute("aria-invalid", "true"),
      attr.attribute("aria-describedby", id <> "-error"),
      ..attributes
    ]
    None, Some(_) -> [attr.attribute("aria-invalid", "true"), ..attributes]
    _, None -> attributes
  }
  field(
    label,
    id,
    required,
    html.input([
      field_style(error),
      identifier,
      attr.required(required),
      ..attributes
    ]),
    error,
  )
}

/// Named field for native validation and autofill. Omit the handler for read-only values.
pub fn form_field(
  label: String,
  id: String,
  name: String,
  kind: String,
  required: Bool,
  value: String,
  on_input: Option(fn(String) -> msg),
  attributes: List(attr.Attribute(msg)),
) -> Element(msg) {
  form_field_with_error(
    label, id, name, kind, required, value, on_input, None, attributes,
  )
}

/// Show the model's validation error alongside a named form control.
pub fn form_field_with_error(
  label: String,
  id: String,
  name: String,
  kind: String,
  required: Bool,
  value: String,
  on_input: Option(fn(String) -> msg),
  error: Option(String),
  attributes: List(attr.Attribute(msg)),
) -> Element(msg) {
  input_field(label, Some(id), required, error, [
    attr.name(name),
    attr.type_(kind),
    attr.value(value),
    case on_input {
      Some(change) -> event.on_input(change)
      None -> attr.readonly(True)
    },
    ..attributes
  ])
}

/// Keep the selected file in the caller's model until they confirm the upload.
pub fn file_picker(choose: fn(Dynamic, String, Int) -> msg) -> Element(msg) {
  let change =
    event.on("change", fn(ev) {
      let file = decode.at(["target", "files", "0"], decode.dynamic)
      case decode.run(ev, file) {
        Ok(f) ->
          case
            decode.run(f, decode.at(["name"], decode.string)),
            decode.run(f, decode.at(["size"], decode.int))
          {
            Ok(name), Ok(size) -> Ok(choose(f, name, size))
            _, _ -> Error([])
          }
        _ -> Error([])
      }
    })
  html.label(
    [
      attr.class(
        "relative grid place-items-center shrink-0 w-11 h-11 bg-zinc-800 text-teal-300 hover:bg-teal-500/10 focus-within:ring-2 focus-within:ring-teal-400",
      ),
      attr.title(
        "Attach a file · JPEG and PNG resize locally · PDF or TXT up to 512 KiB",
      ),
    ],
    [
      html.input([
        attr.type_("file"),
        attr.attribute("aria-label", "Attach a file"),
        attr.attribute("accept", ".jpg,.jpeg,.png,.pdf,.txt"),
        attr.class("absolute inset-0 w-full h-full opacity-0 cursor-pointer"),
        change,
      ]),
      html.svg(
        [
          attr.attribute("aria-hidden", "true"),
          attr.attribute("viewBox", "0 0 24 24"),
          attr.class("w-5 h-5"),
          attr.attribute("fill", "none"),
          attr.attribute("stroke", "currentColor"),
          attr.attribute("stroke-width", "1.8"),
          attr.attribute("stroke-linecap", "round"),
        ],
        [
          svg.path([
            attr.attribute(
              "d",
              "M21 11 12 20a6 6 0 0 1-8.5-8.5L13 2a4 4 0 0 1 5.7 5.7l-9.5 9.5a2 2 0 0 1-2.8-2.8L15 5.8",
            ),
          ]),
        ],
      ),
    ],
  )
}

/// Confirm one attachment without showing a second send control. The caller
/// keeps a separate text draft and restores it after sending or cancelling.
pub fn attachment_confirmation(
  name: String,
  detail: String,
  preview: String,
  error: String,
  label: String,
  state: ButtonState,
  cancel: msg,
  send: msg,
) -> Element(msg) {
  html.div(
    [
      attr.role("group"),
      attr.attribute("aria-label", "Selected file"),
      attr.attribute("data-ui", "attachment-confirmation"),
      attr.attribute("tabindex", "-1"),
      attr.class(
        "min-w-0 bg-zinc-800 border-l-2 border-teal-600 px-2 py-2 focus:outline-none",
      ),
      event.on("keydown", fn(ev) {
        case decode.run(ev, decode.at(["key"], decode.string)), state {
          Ok("Escape"), status if status != ButtonStatePending -> {
            event.prevent_default(ev)
            Ok(cancel)
          }
          _, _ -> Error([])
        }
      }),
    ],
    [
      html.div([attr.class("flex items-center gap-2 min-w-0")], [
        case preview {
          "" -> element_none()
          _ ->
            html.img([
              attr.src(preview),
              attr.alt("Selected image"),
              attr.class("w-12 h-12 shrink-0 object-contain bg-zinc-900"),
            ])
        },
        html.div([attr.class("flex-1 min-w-0")], [
          html.p(
            [attr.class("truncate text-sm font-medium"), attr.title(name)],
            [html.text(name)],
          ),
          html.p(
            [
              attr.role("status"),
              attr.class(
                "text-xs text-zinc-400 tabular-nums [overflow-wrap:anywhere]",
              ),
            ],
            [html.text(detail)],
          ),
        ]),
        case state {
          ButtonStatePending -> element_none()
          _ ->
            compact_action(
              "Cancel",
              "Cancel attachment",
              ColorNeutral,
              ButtonStateNormal,
              cancel,
            )
        },
        case label {
          "" -> element_none()
          _ -> compact_action(label, label, ColorTeal, state, send)
        },
      ]),
      case error {
        "" -> element_none()
        _ ->
          html.p(
            [attr.role("alert"), attr.class("pt-1 text-sm text-orange-300")],
            [html.text(error)],
          )
      },
    ],
  )
}

/// A native dropdown with the shared field style and an opaque option palette.
pub fn form_select(
  label: String,
  id: String,
  name: String,
  options: List(#(String, String)),
  selected: String,
  on_input: fn(String) -> msg,
  attributes: List(attr.Attribute(msg)),
) -> Element(msg) {
  field(
    label,
    Some(id),
    False,
    dropdown(options, selected, on_input, [
      field_style(None),
      attr.id(id),
      attr.name(name),
      ..attributes
    ]),
    None,
  )
}

/// Compact numeric field with native stepping and validation. Keep the text
/// value controlled by the parent even while the user is replacing a number.
pub fn compact_number(
  label: String,
  value: String,
  minimum: String,
  maximum: String,
  step: String,
  on_input: fn(String) -> msg,
  disabled: Bool,
) -> Element(msg) {
  html.label(
    [attr.class("grid min-w-0 gap-1 text-xs font-semibold text-zinc-300")],
    [
      html.text(label),
      html.input([
        attr.class(compact_field <> " font-normal tabular-nums"),
        attr.type_("number"),
        attr.min(minimum),
        attr.max(maximum),
        attr.attribute("step", step),
        attr.required(True),
        attr.disabled(disabled),
        attr.value(value),
        event.on_input(on_input),
      ]),
    ],
  )
}

const compact_field = "w-full min-w-0 h-9 truncate text-sm text-zinc-200 bg-zinc-800 border-l-4 border-zinc-600 p-2 focus:border-teal-400"

/// Pair a compact picker with a visible field label in a dense form.
pub fn labeled_compact_select(
  label: String,
  options: List(#(String, String)),
  value: String,
  on_input: fn(String) -> msg,
  disabled: Bool,
) -> Element(msg) {
  html.label(
    [attr.class("grid gap-1 min-w-0 text-xs font-semibold text-zinc-300")],
    [
      html.text(label),
      compact_form_select(label, options, value, on_input, [
        attr.disabled(disabled),
      ]),
    ],
  )
}

/// Compact picker for panels where a visible heading already explains the options.
pub fn compact_select(
  label: String,
  options: List(#(String, String)),
  selected: String,
  on_input: fn(String) -> msg,
) -> Element(msg) {
  compact_form_select(label, options, selected, on_input, [])
}

/// The same dropdown in a tight space, with optional form or disabled attributes.
pub fn compact_form_select(
  label: String,
  options: List(#(String, String)),
  selected: String,
  on_input: fn(String) -> msg,
  attributes: List(attr.Attribute(msg)),
) -> Element(msg) {
  dropdown(options, selected, on_input, [
    attr.class(compact_field),
    attr.attribute("aria-label", label),
    ..attributes
  ])
}

fn dropdown(
  options: List(#(String, String)),
  selected: String,
  on_input: fn(String) -> msg,
  attributes: List(attr.Attribute(msg)),
) -> Element(msg) {
  html.select(
    [
      attr.attribute("data-ui", "select"),
      event.on_input(on_input),
      ..attributes
    ],
    list.map(options, fn(pair) {
      let #(value, text) = pair
      html.option(
        [
          attr.class("bg-zinc-800 text-zinc-100 whitespace-normal"),
          attr.value(value),
          attr.selected(value == selected),
        ],
        text,
      )
    }),
  )
}

/// Label a single choice, including the row and column when used in a table.
pub fn checkbox(
  label: String,
  name: String,
  value: String,
  enabled: Bool,
  checked: Bool,
  on_check: fn(Bool) -> msg,
) -> Element(msg) {
  scoped_checkbox(label, name, value, enabled, checked, False, "", on_check)
}

/// Accessible native checkbox with a mixed preset state and visible scope.
pub fn scoped_checkbox(
  label: String,
  name: String,
  value: String,
  enabled: Bool,
  checked: Bool,
  mixed: Bool,
  scope: String,
  on_check: fn(Bool) -> msg,
) -> Element(msg) {
  let caption = case scope {
    "" -> element_none()
    _ ->
      html.code(
        [attr.class("text-xs text-left text-zinc-300 [overflow-wrap:anywhere]")],
        [html.text(scope)],
      )
  }
  checkbox_label(label, name, value, enabled, checked, mixed, caption, on_check)
}

/// A checkbox with a visible, clickable label for a single form setting.
pub fn form_checkbox(
  label: String,
  name: String,
  enabled: Bool,
  checked: Bool,
  on_check: fn(Bool) -> msg,
) -> Element(msg) {
  checkbox_label(
    label,
    name,
    "on",
    enabled,
    checked,
    False,
    html.text(label),
    on_check,
  )
}

fn checkbox_label(
  label: String,
  name: String,
  value: String,
  enabled: Bool,
  checked: Bool,
  mixed: Bool,
  caption: Element(msg),
  on_check: fn(Bool) -> msg,
) -> Element(msg) {
  let state = case mixed {
    True -> "mixed"
    False ->
      case checked {
        True -> "true"
        False -> "false"
      }
  }
  html.label(
    [
      attr.class(
        "inline-flex min-w-[44px] min-h-[44px] gap-2 justify-center items-center max-w-full",
      ),
    ],
    [
      html.input([
        attr.type_("checkbox"),
        attr.name(name),
        attr.value(value),
        attr.attribute("aria-label", label),
        attr.disabled(!enabled),
        attr.checked(checked),
        attr.property("indeterminate", mixed),
        attr.attribute("aria-checked", state),
        event.on_check(on_check),
        attr.class(
          "shrink-0 h-5 w-5 [color-scheme:dark] accent-teal-500 cursor-pointer disabled:opacity-50 disabled:cursor-not-allowed focus-visible:ring-2 focus-visible:ring-teal-400",
        ),
      ]),
      caption,
    ],
  )
}

const scope_grid = "grid grid-cols-[minmax(0,1fr)_4rem_4rem] sm:grid-cols-3 items-center gap-1"

/// Keep the headings aligned with both service presets at any viewport width.
pub fn scope_heading() -> Element(msg) {
  html.div([attr.class(scope_grid <> " font-semibold text-sm py-2")], [
    html.text("Service"),
    html.div([attr.class("text-center")], [html.text("Use")]),
    html.div([attr.class("text-center")], [html.text("Manage")]),
  ])
}

/// A service heading with two independently selectable presets.
pub fn scope_group(
  title: String,
  open: Bool,
  toggle: msg,
  use_choice: Element(msg),
  manage_choice: Element(msg),
  children: List(Element(msg)),
) -> Element(msg) {
  html.div([attr.class("border-t border-zinc-700 text-sm text-zinc-300")], [
    html.div([attr.class(scope_grid)], [
      html.button(
        [
          attr.type_("button"),
          attr.attribute("aria-expanded", case open {
            True -> "true"
            False -> "false"
          }),
          attr.class(
            "min-h-[44px] text-left font-semibold hover:text-pink-400 [overflow-wrap:anywhere]",
          ),
          event.on_click(toggle),
        ],
        [
          html.text(
            case open {
              True -> "▾ "
              False -> "▸ "
            }
            <> title,
          ),
        ],
      ),
      html.div([attr.class("text-center")], [use_choice]),
      html.div([attr.class("text-center")], [manage_choice]),
    ]),
    case open {
      True ->
        html.div([attr.class("bg-zinc-900 border-l-2 border-zinc-700 px-2")], [
          html.div(
            [
              attr.class(
                "grid grid-cols-2 sm:hidden text-center text-xs py-2 text-zinc-400",
              ),
            ],
            [
              html.span([], [html.text("Use scope")]),
              html.span([], [html.text("Manage scope")]),
            ],
          ),
          ..children
        ])
      False -> element_none()
    },
  ])
}

/// Present one named action and its resource scopes, stacked on small screens.
pub fn scope_row(
  label: String,
  key: String,
  first: Element(msg),
  second: Element(msg),
) -> Element(msg) {
  html.div(
    [
      attr.class(
        "grid grid-cols-2 sm:grid-cols-3 items-center border-t border-zinc-800 gap-1 py-1 text-sm",
      ),
    ],
    [
      html.div(
        [attr.class("col-span-2 sm:col-span-1 [overflow-wrap:anywhere]")],
        [
          html.text(label),
          html.code([attr.class("block text-zinc-400 text-xs")], [
            html.text(key),
          ]),
        ],
      ),
      html.div([attr.class("text-center min-w-0 [overflow-wrap:anywhere]")], [
        first,
      ]),
      html.div([attr.class("text-center min-w-0 [overflow-wrap:anywhere]")], [
        second,
      ]),
    ],
  )
}

/// Accessible comparison table with a flexible first column and aligned choices.
pub fn choice_table(
  headings: #(String, String, String),
  rows: List(#(String, Element(msg), Element(msg))),
) -> Element(msg) {
  let #(label, first, second) = headings
  let column = fn(text, align) {
    html.th(
      [
        attr.attribute("scope", "col"),
        attr.class(align <> " py-3 font-semibold"),
      ],
      [html.text(text)],
    )
  }
  html.table([attr.class("w-full text-sm text-zinc-300")], [
    html.thead([], [
      html.tr([], [
        column(label, "text-left"),
        column(first, "text-center"),
        column(second, "text-center"),
      ]),
    ]),
    html.tbody(
      [],
      list.map(rows, fn(row) {
        let #(text, left, right) = row
        html.tr([attr.class("border-t border-zinc-700")], [
          html.th(
            [
              attr.attribute("scope", "row"),
              attr.class(
                "font-normal text-left py-3 pr-2 [overflow-wrap:anywhere]",
              ),
            ],
            [html.text(text)],
          ),
          html.td(
            [attr.class("text-center w-16 sm:w-24 [overflow-wrap:anywhere]")],
            [left],
          ),
          html.td(
            [attr.class("text-center w-20 sm:w-24 [overflow-wrap:anywhere]")],
            [right],
          ),
        ])
      }),
    ),
  ])
}

@external(javascript, "../app.ffi.mjs", "focus_leaves")
fn focus_leaves(event: Dynamic) -> Bool

fn dismiss_on_escape(trigger: String, close: msg) -> attr.Attribute(msg) {
  use ev <- event.on("keydown")
  case decode.run(ev, decode.at(["key"], decode.string)) {
    Ok("Escape") -> {
      event.prevent_default(ev)
      focus_element(trigger)
      Ok(close)
    }
    _ -> Error([])
  }
}

/// The model owns open. Enter and Space also activate the native summary.
/// For a popover, send the target value so Escape and focusout close idempotently.
pub fn disclosure(
  title: String,
  style: Disclosure(msg),
  open: Bool,
  toggle: msg,
  content: List(Element(msg)),
) -> Element(msg) {
  let click =
    event.on("click", fn(ev) {
      event.prevent_default(ev)
      Ok(toggle)
    })
  let #(attributes, summary, children) = case style {
    Plain(classes) -> #(
      [attr.class(classes)],
      html.summary([click], [html.text(title)]),
      content,
    )
    Popover(id, description) -> #(
      case open {
        False -> []
        True -> [
          dismiss_on_escape(id, toggle),
          event.on("focusout", fn(ev) {
            case focus_leaves(ev) {
              True -> Ok(toggle)
              False -> Error([])
            }
          }),
        ]
      },
      html.summary(
        [
          click,
          attr.id(id),
          attr.attribute("aria-label", description),
          attr.title(description),
          attr.class(
            "grid place-items-center list-none h-11 w-11 cursor-pointer text-xs font-medium underline underline-offset-2 hover:text-pink-400 focus-visible:text-pink-400 decoration-zinc-600 "
            <> case open {
              True -> "text-pink-400"
              False -> "text-zinc-400"
            },
          ),
        ],
        [html.text(title)],
      ),
      [
        html.div(
          [
            attr.class(
              "absolute z-20 inset-x-0 top-full bg-zinc-900 ring-1 ring-zinc-700 shadow-lg p-2 grid grid-cols-1 gap-1.5",
            ),
          ],
          content,
        ),
      ],
    )
    WithBadge(badge) -> #(
      [],
      html.summary(
        [
          click,
          attr.class(
            "cursor-pointer text-lg font-semibold text-zinc-100 hover:text-pink-400 transition-colors break-words",
          ),
        ],
        [
          html.text(title),
          html.span([attr.class("inline-flex flex-wrap ml-3 gap-2")], [badge]),
        ],
      ),
      [html.div([attr.class("mt-4")], content)],
    )
  }
  html.details([attr.open(open), ..attributes], [summary, ..children])
}

/// Popover floats below a positioned toolbar without pushing other controls down.
pub type Disclosure(msg) {
  Plain(String)
  Popover(id: String, description: String)
  WithBadge(Element(msg))
}

/// Secondary text for form hints and long values such as email addresses.
pub fn help_text(text: String) -> Element(msg) {
  html.p([attr.class("text-sm text-zinc-400 break-words")], [html.text(text)])
}

/// Form textarea component with consistent styling
pub fn form_textarea(
  label label: String,
  value value: String,
  placeholder placeholder: String,
  height_class height_class: String,
  required required: Bool,
  error error: Option(String),
  oninput oninput: fn(String) -> msg,
) -> Element(msg) {
  html.div([attr.class("mb-6")], [
    html.label([attr.class("block text-sm font-semibold text-zinc-300 mb-3")], [
      html.text(label),
      case required {
        True -> html.span([attr.class("text-red-400 ml-1")], [html.text("*")])
        False -> element_none()
      },
    ]),
    html.textarea(
      [
        attr.class(case error {
          Some(_) ->
            "w-full "
            <> height_class
            <> " bg-zinc-800 border-l-2 border-r border-t border-b border-zinc-600 p-4 sm:p-3 text-zinc-100 placeholder-zinc-500 resize-none transition-all duration-300 ease-out outline-none border-l-red-500 focus:border-l-red-400 focus:bg-red-500/5 focus:ring-2 focus:ring-red-400/30"
          None ->
            "w-full "
            <> height_class
            <> " bg-zinc-800 border-l-2 border-r border-t border-b border-zinc-600 p-4 sm:p-3 text-zinc-100 placeholder-zinc-500 resize-none transition-all duration-300 ease-out outline-none border-l-teal-600 focus:border-l-teal-400 focus:bg-teal-500/5 focus:ring-2 focus:ring-teal-400/30"
        }),
        attr.value(value),
        attr.placeholder(placeholder),
        attr.required(required),
        event.on_input(oninput),
      ],
      value,
    ),
    case error {
      Some(error_msg) ->
        html.p(
          [attr.class("text-red-400 text-sm mt-2 flex items-center gap-1")],
          [
            html.span([attr.class("text-red-400")], [html.text("⚠ ")]),
            html.text(error_msg),
          ],
        )
      None -> element_none()
    },
  ])
}

// MODALS ---------------------------------------------------------------------

pub fn modal_backdrop(onclose: msg) -> Element(msg) {
  html.div(
    [
      attr.class("fixed inset-0 z-40 bg-black/60 backdrop-blur-sm"),
      event.on_click(onclose),
    ],
    [],
  )
}

/// Close a selection or dialog with a labeled, keyboard-accessible target.
pub fn close_button(label: String, onclose: msg) -> Element(msg) {
  html.button(
    [
      attr.class("shrink-0 min-w-11 min-h-11 text-zinc-400 hover:text-zinc-200 transition-colors text-2xl"),
      attr.type_("button"),
      event.on_click(onclose),
      attr.attribute("aria-label", label),
      attr.title(label),
    ],
    [html.text("×")],
  )
}

pub fn modal(
  title: String,
  content: List(Element(msg)),
  actions: List(Element(msg)),
  onclose: msg,
) -> Element(msg) {
  html.div(
    [attr.class("fixed inset-0 z-50 flex items-center justify-center p-4")],
    [
      html.div(
        [
          attr.class(
            "bg-zinc-800/80 backdrop-blur-md border-l-2 border-teal-600 border-r border-r-zinc-700 border-t border-t-zinc-700 border-b border-b-zinc-700 max-w-md w-full mx-4 overflow-hidden",
          ),
        ],
        [
          // Header
          html.div(
            [
              attr.class(
                "flex items-center justify-between p-6 border-b border-zinc-700/50",
              ),
            ],
            [
              html.h2([attr.class("text-xl font-semibold text-zinc-100 min-w-0 [overflow-wrap:anywhere]")], [
                html.text(title),
              ]),
              close_button("Close modal", onclose),
            ],
          ),
          // Content
          html.div([attr.class("p-6 space-y-6")], content),
          // Actions
          case actions {
            [] -> element_none()
            _ ->
              html.div(
                [
                  attr.class(
                    "flex justify-end space-x-3 p-6 border-t border-zinc-700/50",
                  ),
                ],
                actions,
              )
          },
        ],
      ),
    ],
  )
}

// EMPTY STATES ---------------------------------------------------------------

pub fn empty_state(
  title: String,
  message: String,
  action: Option(Element(msg)),
) -> Element(msg) {
  html.div([attr.class("py-12 md:py-16 text-center")], [
    html.div([attr.class("max-w-md mx-auto space-y-6")], [
      html.div([attr.class("text-6xl mb-6")], [html.text("📝")]),
      html.h3([attr.class("text-2xl font-light text-zinc-300 mb-4")], [
        html.text(title),
      ]),
      html.p([attr.class("text-zinc-400 text-lg mb-8")], [html.text(message)]),
      case action {
        Some(button) -> button
        None -> element_none()
      },
    ]),
  ])
}

// LINKS ----------------------------------------------------------------------

/// Render an inline link with native keyboard and modified-click navigation.
pub fn link_primary(text: String, route: Route) -> Element(msg) {
  html.a(
    [
      attr.class(
        "text-pink-500 hover:text-pink-400 transition-colors duration-200 underline decoration-pink-500/30 hover:decoration-pink-400 underline-offset-2",
      ),
      attr.href(routes.to_string(route)),
    ],
    [html.text(text)],
  )
}

type InlineMode {
  SingleLine
  ComposeMessage
  EditMessage
}

/// Single-line form with the same validation, focus and submit states as larger fields.
pub fn inline_form(
  label: String,
  hint: String,
  value: String,
  change: fn(String) -> msg,
  action: String,
  state: ButtonState,
  submit: msg,
) -> Element(msg) {
  inline_field(
    label,
    hint,
    value,
    Some(change),
    action,
    state,
    submit,
    SingleLine,
  )
}

/// Multiline chat input. Enter submits, Shift+Enter and IME composition stay native.
pub fn message_form(
  hint: String,
  value: String,
  change: fn(String) -> msg,
  state: ButtonState,
  submit: msg,
) -> Element(msg) {
  inline_field(
    "Message",
    hint,
    value,
    Some(change),
    "Send",
    state,
    submit,
    ComposeMessage,
  )
}

/// Edit in the composer. Escape returns to the untouched draft.
pub fn edit_message_form(
  value: String,
  change: fn(String) -> msg,
  state: ButtonState,
  save: msg,
  cancel: msg,
) -> Element(msg) {
  html.div(
    [
      event.on("keydown", fn(ev) {
        case
          decode.run(ev, decode.at(["key"], decode.string)),
          decode.run(ev, decode.at(["isComposing"], decode.bool))
        {
          Ok("Escape"), Ok(False) if state != ButtonStatePending -> {
            event.prevent_default(ev)
            Ok(cancel)
          }
          _, _ -> Error([])
        }
      }),
    ],
    [
      html.div(
        [
          attr.class(
            "flex items-center justify-between gap-2 pl-2 text-sm text-teal-300 border-l-2 border-teal-600 bg-teal-500/5",
          ),
        ],
        [
          html.span([attr.role("status")], [html.text("Editing message")]),
          case string.byte_size(string.trim(value)) > 4096 {
            True ->
              html.span(
                [attr.role("alert"), attr.class("text-xs text-orange-300")],
                [html.text("Over 4096 B")],
              )
            False -> element_none()
          },
          compact_action(
            "Cancel",
            "Cancel edit",
            ColorNeutral,
            case state {
              ButtonStatePending -> ButtonStateDisabled
              _ -> ButtonStateNormal
            },
            cancel,
          ),
        ],
      ),
      inline_field(
        "Edit message",
        "Write a message",
        value,
        Some(change),
        "Save edit",
        state,
        save,
        EditMessage,
      ),
    ],
  )
}

fn send_on_enter(submit: msg) -> attr.Attribute(msg) {
  use ev <- event.on("keydown")
  let key = decode.run(ev, decode.at(["key"], decode.string))
  let modified =
    list.any(
      ["shiftKey", "ctrlKey", "altKey", "metaKey", "isComposing", "repeat"],
      fn(name) { decode.run(ev, decode.at([name], decode.bool)) == Ok(True) },
    )
  case key, modified {
    Ok("Enter"), False -> {
      event.prevent_default(ev)
      Ok(submit)
    }
    _, _ -> Error([])
  }
}

/// Read-only counterpart to the compact composer, with a copy action.
pub fn copy_field(
  label: String,
  value: String,
  copied: Bool,
  copy: msg,
) -> Element(msg) {
  inline_field(
    label,
    "",
    value,
    None,
    case copied {
      True -> "Copied ✓"
      False -> "Copy " <> string.lowercase(label)
    },
    ButtonStateNormal,
    copy,
    SingleLine,
  )
}

fn inline_field(
  label: String,
  hint: String,
  value: String,
  change: Option(fn(String) -> msg),
  action: String,
  state: ButtonState,
  submit: msg,
  mode: InlineMode,
) -> Element(msg) {
  let multiline = mode != SingleLine
  let color = case change, mode {
    None, _ | _, EditMessage -> ColorTeal
    _, _ -> ColorPink
  }
  let attrs = [
    attr.attribute("aria-label", label),
    attr.placeholder(hint),
    attr.attribute("autocomplete", "off"),
    attr.attribute("enterkeyhint", case mode {
      EditMessage -> "done"
      _ -> "send"
    }),
    attr.class(
      "min-w-0 flex-1 px-2.5 py-2 text-base sm:text-sm " <> field_colors(None),
    ),
    attr.value(value),
    attr.required(change != None && multiline),
    case change {
      Some(on_input) -> event.on_input(on_input)
      None -> attr.readonly(True)
    },
  ]
  action_form(submit, [
    html.div(
      [
        attr.class(case multiline {
          True -> "flex items-end gap-1 min-w-0 p-0.5"
          False -> "flex items-stretch gap-2 min-w-0 p-0.5"
        }),
        attr.attribute("data-ui", "inline-form"),
      ],
      [
        case multiline {
          True ->
            html.textarea(
              [
                attr.attribute("rows", "1"),
                attr.title(case mode {
                  EditMessage -> "Enter to save · Shift+Enter for a new line"
                  _ -> "Enter to send · Shift+Enter for a new line"
                }),
                attr.readonly(
                  state == ButtonStatePending && mode == EditMessage,
                ),
                attr.class(
                  "resize-none min-h-11 max-h-28 [field-sizing:content]",
                ),
                send_on_enter(submit),
                ..attrs
              ],
              value,
            )
          False -> html.input([attr.type_("text"), ..attrs])
        },
        html.button(
          [
            attr.type_("submit"),
            attr.disabled(state != ButtonStateNormal),
            case multiline {
              True ->
                event.on("mousedown", fn(ev) {
                  // Preserve the text selection and mobile keyboard until click.
                  event.prevent_default(ev)
                  Error([])
                })
              False -> attr.none()
            },
            case change {
              None ->
                attr.attribute("aria-label", "Copy " <> string.lowercase(label))
              Some(_) -> attr.none()
            },
            attr.class(
              "shrink-0 min-h-[44px] border-l-4 text-sm transition-colors "
              <> case change {
                None -> "w-36 px-2 "
                Some(_) -> "px-3 "
              }
              <> button_colors(color, state),
            ),
          ],
          [html.text(action)],
        ),
      ],
    ),
  ])
}

/// A constant-size sound control. Both states share the same focus and hit area.
pub fn sound_toggle(label: String, enabled: Bool, toggle: msg) -> Element(msg) {
  let #(pressed, hint, color, icon) = case enabled {
    True -> #(
      "true",
      "Sound on",
      "text-teal-300",
      "M15 8a6 6 0 0 1 0 8M18 5a10 10 0 0 1 0 14",
    )
    False -> #("false", "Sound off", "text-zinc-400", "M16 9l6 6m0-6-6 6")
  }
  html.button(
    [
      attr.type_("button"),
      attr.attribute("aria-label", label),
      attr.attribute("aria-pressed", pressed),
      attr.title(hint),
      attr.class(
        "grid size-11 shrink-0 place-items-center transition-colors hover:bg-zinc-800 focus-visible:outline-teal-400 "
        <> color,
      ),
      event.on_click(toggle),
    ],
    [
      html.svg(
        [
          attr.class("size-5"),
          attr.attribute("aria-hidden", "true"),
          attr.attribute("viewBox", "0 0 24 24"),
          attr.attribute("stroke", "currentColor"),
          attr.attribute("stroke-width", "1.8"),
          attr.attribute("stroke-linecap", "round"),
          attr.attribute("stroke-linejoin", "round"),
          attr.attribute("fill", "none"),
        ],
        [svg.path([attr.attribute("d", "M3 9h4l5-5v16l-5-5H3z" <> icon)])],
      ),
    ],
  )
}

/// A game directory entry with a non-interactive preview of the board.
pub type GameCard(msg) {
  GameCard(
    route: Route,
    title: String,
    subtitle: String,
    players: String,
    detail: String,
    description: String,
    link: String,
    preview: Element(msg),
  )
}

/// Keep the entire entry a single link for keyboard and mouse navigation.
pub fn game_card(game: GameCard(msg)) -> Element(msg) {
  card(string.lowercase(game.title), [
    html.a(
      [attr.href(routes.to_string(game.route)), attr.class("game-feature")],
      [
        html.div([attr.class("space-y-4")], [
          html.div([], [
            html.h2([attr.class("text-2xl font-semibold")], [
              html.text(game.title),
            ]),
            html.p([attr.class("font-light italic text-zinc-400")], [
              html.text(game.subtitle),
            ]),
          ]),
          html.div([attr.class("flex flex-wrap gap-2")], [
            status_badge(game.players, ColorTeal),
            status_badge(game.detail, ColorNeutral),
          ]),
          html.p([attr.class("text-zinc-300")], [html.text(game.description)]),
          html.span([attr.class("game-link inline-block")], [
            html.text(game.link),
          ]),
        ]),
        html.div(
          [attr.class("game-mini"), attr.attribute("aria-hidden", "true")],
          [game.preview],
        ),
      ],
    ),
  ])
}

/// Local display choices for a single surface. The selected choice stays
/// focusable and exposes its state to assistive technology.
pub fn choice_strip(
  label: String,
  choices: List(#(String, Bool, msg)),
) -> Element(msg) {
  html.div(
    [
      attr.role("group"),
      attr.attribute("aria-label", label),
      attr.class("flex w-full"),
    ],
    list.map(choices, fn(option) {
      let #(title, selected, action) = option
      html.button(
        [
          attr.type_("button"),
          attr.attribute("aria-pressed", case selected {
            True -> "true"
            False -> "false"
          }),
          attr.class(
            "flex-1 min-w-0 h-11 text-sm font-semibold border-b-2 transition-colors focus-visible:outline focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-teal-400 "
            <> case selected {
              True -> "text-pink-400 border-pink-600 bg-pink-500/10"
              False -> "text-zinc-400 border-zinc-700 hover:bg-zinc-800 hover:text-zinc-100"
            },
          ),
          event.on_click(action),
        ],
        [html.text(title)],
      )
    }),
  )
}

/// Two or three actions around a central dismiss button. The clipping
/// follows the visible sectors so adjacent controls cannot steal a tap.
pub fn radial_menu(
  label: String,
  options: List(Element(msg)),
  close: msg,
) -> Element(msg) {
  html.div(
    [
      attr.class("ui-radial"),
      attr.role("group"),
      attr.attribute("aria-label", label),
      attr.attribute("data-count", int.to_string(list.length(options))),
    ],
    list.append(
      list.map(options, fn(content) {
        html.div([attr.class("ui-sector")], [content])
      }),
      [
        html.div([attr.class("ui-hub")], [
          close_button("Close selection", close),
        ]),
      ],
    ),
  )
}

/// A keyboard and touch action for a radial menu, with an optional cost.
pub fn radial_action(
  label: String,
  hint: String,
  icon: Element(msg),
  color: Color,
  enabled: Bool,
  action: msg,
) -> Element(msg) {
  let state = case enabled {
    True -> ButtonStateNormal
    False -> ButtonStateDisabled
  }
  html.button(
    [
      attr.type_("button"),
      attr.disabled(!enabled),
      attr.class(
        "flex flex-col items-center justify-center gap-0.5 w-full h-full text-xs font-semibold focus-visible:ring-inset focus-visible:ring-2 focus-visible:ring-white "
        <> button_colors(color, state),
      ),
      event.on_click(action),
    ],
    [
      icon,
      html.span([], [html.text(label)]),
      case hint {
        "" -> element_none()
        _ ->
          html.span([attr.class("font-mono text-zinc-200")], [html.text(hint)])
      },
    ],
  )
}

/// A pointer tool with an equivalent keyboard action. Limit touch capture
/// to the handle so scrolling still works on the rest of the page.
pub fn board_tool(
  label: String,
  color: Color,
  disabled: Bool,
  selected: Bool,
  action: msg,
  handlers: List(attr.Attribute(msg)),
  content: List(Element(msg)),
) -> Element(msg) {
  let state = case disabled {
    True -> ButtonStateDisabled
    False -> ButtonStateNormal
  }
  html.button(
    [
      attr.type_("button"),
      attr.attribute("data-ui", "board-tool"),
      attr.attribute("aria-label", label),
      attr.attribute("aria-pressed", case selected {
        True -> "true"
        False -> "false"
      }),
      attr.disabled(disabled),
      attr.title(label),
      attr.class(
        "flex w-full items-center justify-center gap-2 min-h-14 p-2 text-sm font-medium border-l-4 select-none touch-none enabled:cursor-grab enabled:active:cursor-grabbing focus-visible:outline-teal-300 aria-pressed:ring-1 aria-pressed:ring-inset aria-pressed:ring-current "
        <> button_colors(color, state),
      ),
      mouse.keyboard_click(action),
      ..handlers
    ],
    content,
  )
}

/// A board target with a native keyboard action. Custom pointer handlers
/// own the tap, leaving click for keyboard activation alone.
pub fn board_cell(
  label: String,
  selected: Bool,
  disabled: Bool,
  action: msg,
  draggable: Bool,
  pointer: List(attr.Attribute(msg)),
  piece: Element(msg),
) -> Element(msg) {
  let gesture = case draggable {
    False -> "touch-manipulation enabled:cursor-pointer"
    True -> "touch-none enabled:cursor-grab enabled:active:cursor-grabbing"
  }
  let handlers = case pointer {
    [] -> [event.on_click(action)]
    _ -> [mouse.keyboard_click(action), ..pointer]
  }
  html.button(
    [
      attr.type_("button"),
      attr.attribute("data-ui", "board-cell"),
      attr.attribute("aria-label", label),
      attr.attribute("aria-pressed", case selected {
        True -> "true"
        False -> "false"
      }),
      attr.title(label),
      attr.disabled(disabled),
      attr.class(
        "relative grid w-full aspect-square min-w-0 rounded-full place-items-center disabled:cursor-default enabled:hover:bg-zinc-500/20 focus-visible:outline focus-visible:outline-2 focus-visible:outline-teal-300 aria-pressed:ring-2 aria-pressed:ring-orange-300 " <> gesture,
      ),
      ..handlers
    ],
    [piece],
  )
}

/// Reserve the check mark's column for both states of a choice.
pub fn icon_choice(
  icon: Element(msg),
  label: String,
  hint: String,
  selected: Bool,
  disabled: Bool,
  color: Color,
  action: msg,
) -> Element(msg) {
  html.button(
    [
      attr.type_("button"),
      attr.disabled(disabled),
      attr.attribute("data-ui", "icon-choice"),
      attr.attribute("aria-pressed", case selected {
        True -> "true"
        False -> "false"
      }),
      attr.class(
        "grid grid-cols-[1.75rem_minmax(0,1fr)_1rem] gap-2 items-center p-3 border-l-4 text-left transition-colors hover:bg-zinc-700/40 focus-visible:outline-teal-400 "
        <> case selected, color {
          False, _ -> "border-zinc-600 bg-zinc-500/10"
          True, ColorPink -> "text-pink-400 border-pink-500 bg-pink-500/10"
          True, _ -> "text-teal-300 border-teal-500 bg-teal-500/10"
        },
      ),
      event.on_click(action),
    ],
    [
      html.span([attr.class("grid place-items-center")], [icon]),
      html.span([], [
        html.strong([attr.class("block font-semibold")], [html.text(label)]),
        html.small([attr.class("block text-sm text-zinc-300")], [
          html.text(hint),
        ]),
      ]),
      html.span([attr.attribute("aria-hidden", "true")], [
        html.text(case selected {
          True -> "✓"
          False -> ""
        }),
      ]),
    ],
  )
}

/// Highlight the active participant. A short status fits below the name
/// without changing the toolbar height.
pub fn participant(
  icon: Element(msg),
  name: String,
  description: String,
  active: Bool,
  status: Option(String),
) -> Element(msg) {
  html.span(
    [
      attr.title(description),
      attr.attribute("data-ui", "participant"),
      attr.class(
        "flex items-center min-w-0 h-8 gap-1 px-1 max-[360px]:gap-0.5 max-[360px]:px-0.5 border-l-2 text-sm font-medium "
        <> case active {
          True -> "bg-zinc-700/50 text-zinc-100 border-zinc-200"
          False -> "border-transparent text-zinc-400"
        },
      ),
    ],
    [
      html.span([attr.class("grid place-items-center w-5 shrink-0")], [icon]),
      case status {
        None -> html.span([attr.class("truncate")], [html.text(name)])
        Some(message) ->
          html.span([attr.class("grid min-w-0 leading-4")], [
            html.span([attr.class("truncate")], [html.text(name)]),
            html.span([attr.class("truncate text-xs font-normal")], [
              html.text(" " <> message),
            ]),
          ])
      },
    ],
  )
}

/// Short toolbar actions keep the catalog's normal, pending and disabled states.
pub fn compact_action(
  label: String,
  description: String,
  variant: Color,
  state: ButtonState,
  action: msg,
) -> Element(msg) {
  html.button(
    [
      attr.type_("button"),
      attr.attribute("aria-label", description),
      attr.title(description),
      attr.disabled(state != ButtonStateNormal),
      attr.class(
        "h-10 min-w-0 px-2 truncate text-xs font-medium border-l-2 transition-colors "
        <> button_colors(variant, state),
      ),
      event.on_click(action),
    ],
    [html.text(label)],
  )
}

/// Low-emphasis action alongside a name, timestamp or panel heading.
pub fn quiet_action(
  label: String,
  description: String,
  action: msg,
) -> Element(msg) {
  html.button(
    [
      attr.type_("button"),
      attr.attribute("aria-label", description),
      attr.title(description),
      event.on_click(action),
      attr.class(
        "shrink-0 min-w-7 min-h-7 text-xs font-medium text-zinc-400 hover:text-pink-400 underline underline-offset-2 decoration-zinc-600 hover:decoration-pink-400 focus-visible:text-pink-400",
      ),
    ],
    [html.text(label)],
  )
}

// Render literal text except for complete HTTP(S) words. Never interpret markup.
fn linked_text(body: String) -> List(Element(msg)) {
  case string.contains(body, "http") {
    False -> [html.text(body)]
    True ->
      body
      |> string.split("\n")
      |> list.map(fn(line) {
        line
        |> string.split(" ")
        |> list.map(fn(word) {
          case
            string.starts_with(word, "https://")
            || string.starts_with(word, "http://")
          {
            True ->
              html.a(
                [
                  attr.href(word),
                  attr.attribute("target", "_blank"),
                  attr.attribute("rel", "noopener noreferrer"),
                  attr.class("text-teal-300 underline"),
                ],
                [html.text(word)],
              )
            False -> html.text(word)
          }
        })
        |> list.intersperse(html.text(" "))
        |> element.fragment
      })
      |> list.intersperse(html.text("\n"))
  }
}

/// One row of navigation, context and secondary controls for a conversation.
pub fn conversation_header(
  inbox: Route,
  unread: Int,
  title: String,
  status: String,
  color: Color,
  open: Bool,
  toggle: Option(msg),
) -> Element(msg) {
  html.div([attr.class("flex items-center gap-2 min-w-0 font-sans")], [
    html.a(
      [
        attr.href(routes.to_string(inbox)),
        attr.attribute("aria-label", "All chats"),
        attr.class(
          "inline-flex items-center gap-1 shrink-0 h-11 px-1 text-sm text-teal-300 hover:text-teal-200 focus-visible:underline",
        ),
      ],
      [
        html.span(
          [attr.attribute("aria-hidden", "true"), attr.class("text-lg")],
          [html.text("←")],
        ),
        html.text("Chats"),
        case unread > 0 {
          True -> status_badge(int.to_string(unread), ColorPink)
          False -> element_none()
        },
      ],
    ),
    html.h1(
      [
        attr.class("flex-1 min-w-0 text-center leading-tight"),
        attr.id("chat-room-title"),
      ],
      [
        case title {
          "" -> element_none()
          _ ->
            html.span(
              [
                attr.class("block truncate text-sm font-semibold text-zinc-100"),
                attr.title(title),
              ],
              [html.text(title)],
            )
        },
        case status {
          "" -> element_none()
          _ ->
            html.span(
              [
                attr.class(
                  "block truncate text-xs "
                  <> case color {
                    ColorGreen -> "text-green-400"
                    ColorOrange -> "text-orange-400"
                    ColorTeal -> "text-teal-300"
                    _ -> "text-zinc-400"
                  },
                ),
              ],
              [html.text(status)],
            )
        },
      ],
    ),
    html.button(
      [
        attr.type_("button"),
        attr.id("chat-options-trigger"),
        attr.attribute("aria-label", "Conversation options"),
        attr.attribute("aria-expanded", case open {
          True -> "true"
          False -> "false"
        }),
        attr.class(
          "h-11 shrink-0 px-2 text-sm font-medium hover:text-pink-400 focus-visible:underline disabled:opacity-40 "
          <> case open {
            True -> "text-pink-400"
            False -> "text-zinc-300"
          },
        ),
        case toggle {
          Some(msg) -> event.on_click(msg)
          None -> attr.disabled(True)
        },
        case open, toggle {
          True, Some(msg) -> dismiss_on_escape("chat-options-trigger", msg)
          _, _ -> attr.none()
        },
      ],
      [
        html.text(case open {
          True -> "Done"
          False -> "Options"
        }),
      ],
    ),
  ])
}

/// Keep a long options panel scrollable without pushing the composer off screen.
pub fn conversation_options(
  close: msg,
  content: List(Element(msg)),
) -> Element(msg) {
  html.section(
    [
      attr.attribute("aria-label", "Conversation options"),
      attr.class(
        "shrink-0 max-h-[45dvh] overflow-y-auto overscroll-contain space-y-2 bg-zinc-800 p-3 border-b border-zinc-700",
      ),
      dismiss_on_escape("chat-options-trigger", close),
    ],
    content,
  )
}

/// A compact message menu trigger with a larger hit area than its glyph.
pub fn message_menu(id: String, open: Bool, toggle: msg) -> Element(msg) {
  html.button(
    [
      attr.type_("button"),
      attr.id("message-trigger-" <> id),
      case open {
        True -> attr.attribute("aria-controls", "message-panel-" <> id)
        False -> attr.none()
      },
      attr.attribute("aria-label", "Message actions"),
      attr.title("Message actions"),
      attr.attribute("aria-expanded", case open {
        True -> "true"
        False -> "false"
      }),
      attr.class(
        "shrink-0 h-8 w-10 tracking-wider hover:bg-zinc-700/50 focus-visible:outline-teal-300 "
        <> case open {
          True -> "bg-zinc-700/50 text-pink-400"
          False -> "text-zinc-400 hover:text-teal-300"
        },
      ),
      event.on_click(toggle),
    ],
    [html.text("•••")],
  )
}

/// Keep the controls next to the selected message, inside the scrollable log.
pub fn message_actions(
  id: String,
  close: msg,
  content: List(Element(msg)),
) -> Element(msg) {
  html.div(
    [
      attr.role("group"),
      attr.attribute("aria-label", "Actions for this message"),
      attr.id("message-panel-" <> id),
      attr.attribute("tabindex", "-1"),
      attr.class(
        "bg-zinc-800 p-1 border-l-2 border-teal-600 space-y-1 focus:outline-none",
      ),
      dismiss_on_escape("message-trigger-" <> id, close),
    ],
    content,
  )
}

/// Touch and keyboard choices for inserting emoji or toggling a reaction.
pub fn emoji_bar(
  choices: List(String),
  reaction: Option(String),
  choose: fn(String) -> msg,
) -> Element(msg) {
  html.div(
    [attr.class("flex gap-0.5 sm:gap-1")],
    list.map(choices, fn(emoji) {
      let selected = reaction == Some(emoji)
      let label = case reaction, selected {
        None, _ -> "Insert " <> emoji
        _, True -> "Remove " <> emoji
        _, False -> "React " <> emoji
      }
      html.button(
        [
          attr.type_("button"),
          attr.title(label),
          attr.attribute("aria-label", label),
          case reaction, selected {
            None, _ -> attr.none()
            _, True -> attr.attribute("aria-pressed", "true")
            _, False -> attr.attribute("aria-pressed", "false")
          },
          attr.class(
            "h-10 min-w-0 flex-1 text-base hover:bg-zinc-700/60 focus-visible:outline-teal-300 "
            <> case selected {
              True -> "bg-teal-500/10 ring-1 ring-inset ring-teal-600"
              False -> ""
            },
          ),
          event.on_click(choose(emoji)),
        ],
        [html.text(emoji)],
      )
    }),
  )
}

/// Message bodies for chat, including the redacted state after a deletion.
pub type MessageBody {
  MessageText(String)
  MessageFollowup(String)
  MessageFile(name: String, url: String, image: Bool)
  MessageDeleted
}

fn attachment(name: String, url: String, image: Bool) -> Element(msg) {
  let inline = url <> "?inline=1"
  html.div([attr.class("flex items-center gap-3 py-1")], [
    case image {
      True ->
        html.a(
          [
            attr.href(inline),
            attr.attribute("target", "_blank"),
            attr.attribute("rel", "noopener noreferrer"),
            attr.attribute("aria-label", "View image " <> name),
            attr.title("View full image"),
            attr.class("shrink-0 max-w-[42%] focus-visible:outline-teal-300"),
          ],
          [
            html.img([
              attr.src(inline),
              attr.alt(name),
              attr.attribute("loading", "lazy"),
              attr.class("max-w-full max-h-[min(9rem,20dvh)] object-contain"),
            ]),
          ],
        )
      False -> element_none()
    },
    html.a(
      [
        attr.href(url),
        attr.attribute("download", name),
        attr.attribute("aria-label", "Download attachment " <> name),
        attr.title(name),
        attr.class(
          "flex-1 min-w-0 flex gap-2 min-h-9 text-sm text-teal-300 hover:text-teal-200 focus-visible:outline-teal-300 "
          <> case image {
            True -> "flex-col justify-center"
            False -> "items-center"
          },
        ),
      ],
      [
        html.span([attr.class("min-w-0 truncate text-zinc-200")], [
          html.text(name),
        ]),
        html.span(
          [attr.class("shrink-0 text-xs underline underline-offset-2")],
          [html.text("Download")],
        ),
      ],
    ),
  ])
}

/// Compact message row shared by standalone conversations and embedded chat.
pub fn chat_message(
  author: String,
  mine: Bool,
  time: String,
  badge: Element(msg),
  body: MessageBody,
  report: Option(msg),
) -> Element(msg) {
  let tint = case mine {
    True -> "bg-teal-500/5 border-teal-600"
    False -> "bg-zinc-500/5 border-zinc-700"
  }
  let timestamp =
    html.span([attr.class("shrink-0 text-zinc-400 tabular-nums")], [
      html.text(time),
    ])
  case body {
    MessageFollowup(text) ->
      html.div(
        [
          attr.class(
            "flex gap-2 items-start text-xs min-w-0 px-2.5 py-0.5 border-l-2 [overflow-wrap:anywhere] "
            <> tint,
          ),
        ],
        [
          html.strong([attr.class("sr-only")], [html.text(author)]),
          html.p(
            [
              attr.class(
                "flex-1 min-w-0 py-1 text-sm leading-5 text-zinc-100 whitespace-pre-wrap",
              ),
            ],
            linked_text(text),
          ),
          badge,
          html.div([attr.class("py-1.5")], [timestamp]),
        ],
      )
    MessageDeleted ->
      html.div(
        [
          attr.class(
            "flex items-center gap-2 px-2.5 py-1 text-xs text-zinc-400",
          ),
        ],
        [
          html.span([attr.class("min-w-0 truncate")], [html.text(author)]),
          html.em([attr.class("shrink-0")], [html.text("Message deleted")]),
          html.span([attr.class("ml-auto tabular-nums")], [html.text(time)]),
        ],
      )
    _ ->
      html.div(
        [
          attr.class(
            "shrink-0 min-w-0 px-2.5 pt-0.5 pb-1.5 border-l-2 [overflow-wrap:anywhere] "
            <> tint,
          ),
        ],
        [
          html.div([attr.class("flex gap-2 items-center text-xs")], [
            html.strong(
              [
                attr.title(author),
                attr.class(
                  "flex-1 min-w-0 truncate font-semibold "
                  <> case mine {
                    True -> "text-teal-300"
                    False -> "text-zinc-200"
                  },
                ),
              ],
              [html.text(author)],
            ),
            badge,
            timestamp,
            case report {
              Some(action) -> quiet_action("Report", "Report message", action)
              None -> element_none()
            },
          ]),
          case body {
            MessageText(text) ->
              html.p(
                [
                  attr.class(
                    "text-sm leading-5 text-zinc-100 whitespace-pre-wrap",
                  ),
                ],
                linked_text(text),
              )
            MessageFile(name, url, image) -> attachment(name, url, image)
            MessageDeleted | MessageFollowup(_) -> element_none()
          },
        ],
      )
  }
}

/// A single-line reference stays outside the editable message text.
pub fn reply_link(author: String, excerpt: String, open: msg) -> Element(msg) {
  html.button([
    attr.type_("button"),
    attr.attribute("aria-label", "Go to original message"),
    attr.title(author <> " · " <> excerpt),
    attr.class("block w-full text-left truncate border-l-2 border-teal-600 bg-teal-500/5 py-2 px-2.5 text-xs text-zinc-300 hover:bg-teal-500/10 focus-visible:outline-teal-400"),
    event.on_click(open),
  ], [
    html.strong([attr.class("text-teal-300")], [html.text("↩ " <> author <> " · ")]),
    html.text(excerpt),
  ])
}

/// Overlay the catch-up action so the composer and history keep their height.
pub fn latest_button(unread: Int, action: msg) -> Element(msg) {
  let label = case unread > 0 {
    True -> int.to_string(unread) <> " new ↓"
    False -> "Latest ↓"
  }
  html.div([attr.class("relative shrink-0 h-0")], [
    html.button([
      attr.type_("button"),
      attr.attribute("aria-label", "Jump to latest"),
      attr.title("Jump to latest and mark as read"),
      attr.class("absolute bottom-1 right-2 z-10 min-h-10 border-l-2 border-teal-500 bg-zinc-800 px-3 text-sm text-teal-300 shadow-lg hover:bg-zinc-700 focus-visible:outline-teal-400"),
      event.on_click(action),
    ], [html.text(label)]),
  ])
}

/// Newest first in the model. Anchor the latest reply beside the composer.
pub fn chat_log(
  empty: String,
  messages: List(#(String, Element(msg))),
) -> Element(msg) {
  element.keyed(
    html.div(
      [
        attr.role("log"),
        attr.attribute("aria-label", "Conversation"),
        attr.attribute("aria-relevant", "additions"),
        attr.attribute("tabindex", "0"),
        attr.class(
          "flex flex-col-reverse gap-1 flex-1 min-h-0 overflow-y-auto overscroll-contain focus-visible:outline focus-visible:-outline-offset-2 focus-visible:outline-teal-400",
        ),
      ],
      _,
    ),
    case messages {
      [] -> [
        #(
          "empty",
          html.div([attr.class("m-auto text-center")], [help_text(empty)]),
        ),
      ]
      _ ->
        list.map(messages, fn(row) {
          #(
            row.0,
            html.div(
              [
                attr.attribute("data-seq", row.0),
                attr.class("shrink-0 min-w-0"),
              ],
              [row.1],
            ),
          )
        })
    },
  )
}

/// A panel is kept mounted so controls, scroll positions and focus survive updates.
pub type Tab(msg) {
  Tab(route: Route, label: String, unread: Int, content: Element(msg))
}

@external(javascript, "../app.ffi.mjs", "focus_element")
fn focus_element(id: String) -> Nil

@external(javascript, "../app.ffi.mjs", "activate_tab")
fn activate_tab(id: String) -> Nil

fn tab_keys(prefix: String, count: Int, index: Int) -> attr.Attribute(msg) {
  use ev <- event.on("keydown")
  let last = count - 1
  let target = case decode.run(ev, decode.at(["key"], decode.string)) {
    Ok("Home") -> 0
    Ok("End") -> last
    Ok(" ") -> index
    Ok("ArrowLeft") if index == 0 -> last
    Ok("ArrowLeft") -> index - 1
    Ok("ArrowRight") if index == last -> 0
    Ok("ArrowRight") -> index + 1
    _ -> -1
  }
  case target {
    -1 -> Error([])
    _ -> {
      event.prevent_default(ev)
      activate_tab(prefix <> "-tab-" <> int.to_string(target))
      Error([])
    }
  }
}

/// Each tab is a real link. The router owns selection for initial loads,
/// mouse, keyboard, Back and Forward. Inactive panels stay mounted.
pub fn tabbed_panel(
  id: String,
  label: String,
  header: Element(msg),
  tabs: List(Tab(msg)),
  selected: Route,
) -> Element(msg) {
  let buttons =
    list.index_map(tabs, fn(tab, i) {
      let active = tab.route == selected
      let suffix = int.to_string(i)
      html.a(
        [
          attr.href(routes.to_string(tab.route)),
          attr.role("tab"),
          attr.id(id <> "-tab-" <> suffix),
          attr.attribute("aria-controls", id <> "-panel-" <> suffix),
          attr.attribute("aria-selected", case active {
            True -> "true"
            False -> "false"
          }),
          attr.attribute("tabindex", case active {
            True -> "0"
            False -> "-1"
          }),
          attr.class(
            "relative flex flex-1 min-w-0 h-11 justify-center items-center whitespace-nowrap text-sm font-semibold border-b-2 transition-colors focus-visible:outline focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-teal-400 "
            <> case list.length(tabs) >= 4 {
              True -> "max-[360px]:text-xs max-[360px]:flex-auto "
              False -> ""
            }
            <> case active {
              True -> "text-pink-400 border-pink-600 bg-pink-500/10"
              False ->
                "text-zinc-400 border-zinc-700 hover:bg-zinc-800 hover:text-zinc-100"
            },
          ),
          tab_keys(id, list.length(tabs), i),
        ],
        [
          html.span([], [html.text(tab.label)]),
          case tab.unread {
            0 -> element_none()
            n ->
              html.span(
                [
                  attr.class(
                    "absolute right-0.5 top-1 min-w-4 bg-orange-500/10 text-orange-300 text-xs tabular-nums",
                  ),
                  attr.attribute("aria-label", int.to_string(n) <> " unread"),
                ],
                [
                  html.text(case n > 99 {
                    True -> "99+"
                    False -> int.to_string(n)
                  }),
                ],
              )
          },
        ],
      )
    })
  let panels =
    list.index_map(tabs, fn(tab, i) {
      let suffix = int.to_string(i)
      html.div(
        [
          attr.role("tabpanel"),
          attr.id(id <> "-panel-" <> suffix),
          attr.attribute("aria-labelledby", id <> "-tab-" <> suffix),
          attr.attribute("tabindex", "0"),
          attr.class(case tab.route == selected {
            True ->
              "flex flex-col flex-1 min-h-0 min-w-0 overflow-y-auto overscroll-contain focus-visible:outline focus-visible:-outline-offset-2 focus-visible:outline-teal-400"
            False -> "hidden"
          }),
        ],
        [tab.content],
      )
    })
  card_frame(id, "flex flex-col min-h-0 h-full " <> panel_padding, [
    html.div([attr.class("relative min-h-11 shrink-0 flex items-center")], [header]),
    html.div(
      [
        attr.role("tablist"),
        attr.attribute("aria-label", label),
        attr.class("flex shrink-0 mb-2"),
      ],
      buttons,
    ),
    ..panels
  ])
}

// LAYOUT HELPERS -------------------------------------------------------------

pub fn content_container(content: List(Element(msg))) -> Element(msg) {
  html.div([attr.class("space-y-6")], content)
}

pub fn flex_between(left: Element(msg), right: Element(msg)) -> Element(msg) {
  html.div([attr.class("flex items-center justify-between")], [left, right])
}

// MODERN UTILITIES -----------------------------------------------------------

pub fn glass_panel(content: List(Element(msg))) -> Element(msg) {
  html.div(
    [
      attr.class(
        "bg-zinc-800/80 backdrop-blur-md px-4 py-6 border border-white/10",
      ),
    ],
    content,
  )
}

/// Status badge component for displaying state (active/inactive, etc.)
pub fn status_badge(text: String, variant: Color) -> Element(msg) {
  let color_classes = case variant {
    ColorNeutral -> "bg-zinc-600/20 text-zinc-400 ring-zinc-600/30"
    ColorPink -> "bg-pink-600/20 text-pink-400 ring-pink-600/30"
    ColorTeal -> "bg-teal-600/20 text-teal-400 ring-teal-600/30"
    ColorOrange -> "bg-orange-600/20 text-orange-400 ring-orange-600/30"
    ColorRed -> "bg-red-600/20 text-red-400 ring-red-600/30"
    ColorGreen -> "bg-green-600/20 text-green-400 ring-green-600/30"
  }

  html.span(
    [
      attr.class(
        "inline-flex shrink-0 items-center  px-2 py-1 text-xs font-medium ring-1 ring-inset "
        <> color_classes,
      ),
    ],
    [html.text(text)],
  )
}

/// Give a status badge a keyboard-accessible action when it is editable.
pub fn status_action(
  text: String,
  variant: Color,
  label: String,
  action: msg,
) -> Element(msg) {
  html.button(
    [
      attr.type_("button"),
      attr.class("cursor-pointer focus-visible:outline-teal-400"),
      attr.title(label),
      attr.attribute("aria-label", label),
      event.on_click(action),
    ],
    [status_badge(text, variant)],
  )
}

const panel_padding = "px-4 pt-1.5 pb-4"

/// Align a standalone toolbar with the header of a tabbed panel.
pub fn panel_card(key: String, content: List(Element(msg))) -> Element(msg) {
  card_frame(key, panel_padding, content)
}

/// Card component with consistent styling
pub fn card(key: String, content: List(Element(msg))) -> Element(msg) {
  card_frame(key, "block px-4 py-6 my-4", content)
}

fn card_frame(
  key: String,
  layout: String,
  content: List(Element(msg)),
) -> Element(msg) {
  html.div(
    [
      attr.class(
        "card group/"
        <> key
        <> " relative hover:bg-zinc-700/10 border-l-8 border-zinc-700 hover:border-pink-700 transition-colors duration-150 "
        <> layout,
      ),
    ],
    [
      // static corner accents
      html.span(
        [
          attr.class(
            "card-corner pointer-events-none absolute top-0 right-0 w-6 h-6 border-t-2 border-r-2 border-zinc-700",
          ),
        ],
        [],
      ),
      html.span(
        [
          attr.class(
            "card-corner pointer-events-none absolute top-0 left-0 w-6 h-6 border-t-2 border-zinc-700",
          ),
        ],
        [],
      ),
      html.span(
        [
          attr.class(
            "card-corner pointer-events-none absolute bottom-0 right-0 w-6 h-6 border-b-2 border-r-2 border-zinc-700",
          ),
        ],
        [],
      ),
      html.span(
        [
          attr.class(
            "card-corner pointer-events-none absolute bottom-0 left-0 w-6 h-6 border-b-2 border-zinc-700",
          ),
        ],
        [],
      ),
      ..content
    ],
  )
}

/// Card with custom title
pub fn card_with_title(
  key _key: String,
  title title: String,
  content content: List(Element(msg)),
) -> Element(msg) {
  html.div(
    [
      attr.class(
        "card relative transition-colors duration-150 hover:bg-zinc-700/10 block border-l-8 border-zinc-700 px-4 py-6 my-4 hover:border-pink-700",
      ),
    ],
    [
      // static corner accents
      html.span(
        [
          attr.class(
            "card-corner pointer-events-none absolute top-0 right-0 w-6 h-6 border-t-2 border-r-2 border-zinc-700",
          ),
        ],
        [],
      ),
      html.span(
        [
          attr.class(
            "card-corner pointer-events-none absolute top-0 left-0 w-6 h-6 border-t-2 border-zinc-700",
          ),
        ],
        [],
      ),
      html.span(
        [
          attr.class(
            "card-corner pointer-events-none absolute bottom-0 right-0 w-6 h-6 border-b-2 border-r-2 border-zinc-700",
          ),
        ],
        [],
      ),
      html.span(
        [
          attr.class(
            "card-corner pointer-events-none absolute bottom-0 left-0 w-6 h-6 border-b-2 border-zinc-700",
          ),
        ],
        [],
      ),
      html.div([attr.class("mb-2")], [
        html.h3([attr.class("text-lg font-semibold text-zinc-100")], [
          html.text(title),
        ]),
      ]),
      html.div([], content),
    ],
  )
}

/// Notice/toast component for inline notifications
pub fn notice(
  message: String,
  variant: Color,
  dismissible: Bool,
  onclose: Option(msg),
) -> Element(msg) {
  let color_classes = case variant {
    ColorNeutral -> "bg-zinc-600/20 text-zinc-300 border-zinc-600/50"
    ColorPink -> "bg-pink-600/20 text-pink-300 border-pink-600/50"
    ColorTeal -> "bg-teal-600/20 text-teal-300 border-teal-600/50"
    ColorOrange -> "bg-orange-600/20 text-orange-300 border-orange-600/50"
    ColorRed -> "bg-red-600/20 text-red-300 border-red-600/50"
    ColorGreen -> "bg-green-600/20 text-green-300 border-green-600/50"
  }

  html.div(
    [
      attr.class(
        "flex items-center justify-between  border p-4 " <> color_classes,
      ),
    ],
    [
      html.p([attr.class("text-sm font-medium")], [html.text(message)]),
      case dismissible, onclose {
        True, Some(close_msg) ->
          html.button(
            [
              attr.class("text-sm hover:opacity-75 transition-opacity"),
              event.on_click(close_msg),
            ],
            [html.text("×")],
          )
        _, _ -> element_none()
      },
    ],
  )
}

/// Skeleton loader for content placeholders
pub fn skeleton_text(lines: Int) -> Element(msg) {
  let line_elements =
    list.range(1, lines)
    |> list.map(fn(_) {
      html.div([attr.class("h-4 bg-zinc-700  animate-pulse mb-2")], [])
    })

  html.div([attr.class("space-y-2")], line_elements)
}

/// Skeleton loader for article cards
pub fn skeleton_card() -> Element(msg) {
  html.div(
    [attr.class("bg-zinc-800  border border-zinc-700 p-6 animate-pulse")],
    [
      html.div([attr.class("h-6 bg-zinc-700  mb-4 w-3/4")], []),
      html.div([attr.class("h-4 bg-zinc-700  mb-2")], []),
      html.div([attr.class("h-4 bg-zinc-700  mb-2 w-5/6")], []),
      html.div([attr.class("h-4 bg-zinc-700  w-2/3")], []),
    ],
  )
}

pub fn simple_paragraph(text: String) -> Element(msg) {
  html.p([attr.class("pt-8")], [html.text(text)])
}
