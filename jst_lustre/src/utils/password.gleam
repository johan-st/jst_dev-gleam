//// New credentials only. Existing passwords are verified unchanged.

import gleam/int
import gleam/list
import gleam/option.{type Option, None, Some}
import gleam/string

@external(javascript, "./password.ffi.mjs", "has_digit")
fn has_digit(value: String) -> Bool

@external(javascript, "./password.ffi.mjs", "has_special")
fn has_special(value: String) -> Bool

pub const requirements = "Use at least 8 characters, including a number and a special character such as !, # or +."

/// Count Unicode code points and enforce the same UTF-8 byte limit as Who.
pub fn problem(value: String) -> Option(String) {
  let remaining = 8 - list.length(string.to_utf_codepoints(value))
  case remaining, string.byte_size(value) {
    _, bytes if bytes > 256 -> Some("Password too long. Use fewer characters.")
    1, _ -> Some("Password too short. Add 1 more character.")
    n, _ if n > 1 ->
      Some(
        "Password too short. Add " <> int.to_string(n) <> " more characters.",
      )
    _, _ ->
      case has_digit(value), has_special(value) {
        False, False -> Some("Add a number and a special character.")
        False, True -> Some("Add a number.")
        True, False -> Some("Add a special character such as !, # or +.")
        True, True -> None
      }
  }
}
