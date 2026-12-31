//// Shared account fields for accepting an invitation and editing a profile.

import birl
import gleam/list
import gleam/option.{None, Some}
import gleam/string
import lustre/attribute as attr
import lustre/element.{type Element}
import lustre/element/html
import utils/password
import utils/user
import view/ui

/// A write-only editor can leave the existing username untouched.
pub fn username(
  value: String,
  required: Bool,
  change: fn(user.Edit) -> msg,
) -> Element(msg) {
  ui.form_field(
    "Username",
    "username",
    "username",
    "text",
    required,
    value,
    Some(fn(text) { change(user.Username(text)) }),
    [
      attr.autocomplete("username"),
      attr.pattern("[A-Za-z0-9][A-Za-z0-9._\\-]{1,39}"),
      attr.attribute("maxlength", "40"),
    ],
  )
}

/// The same live feedback applies at signup and when changing a password.
pub fn new_password(
  label: String,
  value: String,
  change: fn(String) -> msg,
) -> Element(msg) {
  html.div([], [
    ui.form_field_with_error(
      label,
      "password",
      "password",
      "password",
      True,
      value,
      Some(change),
      case value {
        "" -> None
        _ -> password.problem(value)
      },
      [
        attr.autocomplete("new-password"),
        attr.attribute("minlength", "8"),
        attr.attribute("maxlength", "256"),
      ],
    ),
    ui.help_text(password.requirements),
  ])
}

/// Personal details are optional and visible only in private account views.
pub fn optional(
  fields: user.Fields,
  change: fn(user.Edit) -> msg,
) -> Element(msg) {
  let field = fn(label, name, kind, value, edit, autocomplete, limit) {
    ui.form_field(
      label,
      name,
      name,
      kind,
      False,
      value,
      Some(fn(text) { change(edit(text)) }),
      [attr.autocomplete(autocomplete), ..limit],
    )
  }
  let name_limit = [attr.attribute("maxlength", "100")]
  html.div([], [
    ui.help_text(
      "These details are optional. People who manage user accounts can see them.",
    ),
    html.div([attr.class("grid sm:grid-cols-2 gap-x-4 mt-4")], [
      field(
        "First name",
        "first_name",
        "text",
        fields.first_name,
        user.FirstName,
        "given-name",
        name_limit,
      ),
      field(
        "Last name",
        "last_name",
        "text",
        fields.last_name,
        user.LastName,
        "family-name",
        name_limit,
      ),
      field(
        "Email address",
        "email",
        "email",
        fields.email,
        user.Email,
        "email",
        [
          attr.placeholder("name@example.com"),
          attr.attribute("maxlength", "254"),
        ],
      ),
      field(
        "Birthday",
        "birthday",
        "date",
        fields.birthday,
        user.Birthday,
        "bday",
        [attr.attribute("max", birl.to_naive_date_string(birl.now()))],
      ),
    ]),
  ])
}

/// Omit empty rows in People and read-only profile views.
pub fn summary(fields: user.Fields) -> List(Element(msg)) {
  let name = string.trim(fields.first_name <> " " <> fields.last_name)
  [#("Name", name), #("Email", fields.email), #("Birthday", fields.birthday)]
  |> list.filter_map(fn(pair) {
    case pair {
      #(_, "") -> Error(Nil)
      #(label, value) -> Ok(ui.help_text(label <> " · " <> value))
    }
  })
}
