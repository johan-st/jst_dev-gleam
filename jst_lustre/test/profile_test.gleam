import gleam/json
import gleam/option.{None, Some}
import gleam/uri
import gleeunit/should
import lustre/effect
import session
import utils/remote_data.{NotInitialized, Pending} as rd
import utils/user

fn viewer() -> session.Session {
  let assert Ok(auth) =
    json.parse(
      "{\"subject\":\"viewer\",\"expiresAt\":1900000000,\"permissions\":[\"profile.read\"]}",
      session.session_decoder(),
    )
  auth
}

fn profile() -> user.UserFull {
  let fields =
    user.Fields("viewer", "viewer@example.invalid", "Kim", "Lee", "2000-02-29")
  user.UserFull("viewer", 1, fields, False, [])
}

pub fn password_only_cannot_fetch_personal_details_test() {
  let assert Ok(base) = uri.parse("https://example.invalid/profile")
  let assert Ok(auth) =
    json.parse(
      "{\"subject\":\"viewer\",\"expiresAt\":1900000000,\"permissions\":[\"profile.password\"]}",
      session.session_decoder(),
    )
  let assert #(rd.Loaded(profile, _, _), fetch) =
    user.load_profile(NotInitialized, auth, base, fn(id, result) {
      #(id, result)
    })
  profile.id |> should.equal("viewer")
  profile.fields |> should.equal(user.empty_fields)
  fetch |> should.equal(effect.none())
}

pub fn profile_waits_for_session_then_loads_once_test() {
  let assert Ok(base) = uri.parse("https://example.invalid/profile")
  let got = fn(id, result) { #(id, result) }
  let #(waiting, effects) =
    user.load_profile(NotInitialized, session.Pending, base, got)
  waiting |> should.equal(NotInitialized)
  effects |> should.equal(effect.none())
  let #(request, fetch) = user.load_profile(waiting, viewer(), base, got)
  let assert Pending(_, _) = request
  fetch |> should.not_equal(effect.none())
  user.load_profile(request, viewer(), base, got)
  |> should.equal(#(request, effect.none()))
  let loaded = rd.to_loaded(request, profile())
  user.load_profile(loaded, viewer(), base, got)
  |> should.equal(#(loaded, effect.none()))
}

pub fn profile_starts_on_login_without_navigation_test() {
  let assert Ok(base) = uri.parse("https://example.invalid/profile")
  let got = fn(id, result) { #(id, result) }
  let #(state, effects) =
    user.load_profile(NotInitialized, session.Unauthenticated, base, got)
  effects |> should.equal(effect.none())
  let assert #(Pending(_, _), _) = user.load_profile(state, viewer(), base, got)
  Nil
}

pub fn password_change_only_sends_passwords_test() {
  user.ChangePassword("current", "replacement")
  |> user.encode_user_update_me_request
  |> should.equal("{\"oldPassword\":\"current\",\"password\":\"replacement\"}")
}

pub fn profile_edits_omit_unchanged_fields_test() {
  let current = profile()
  user.ChangeProfile(
    current,
    user.Fields(..current.fields, email: "new@example.invalid"),
    False,
  )
  |> user.encode_user_update_me_request
  |> should.equal("{\"email\":\"new@example.invalid\"}")
  user.ChangeProfile(
    current,
    user.Fields(..current.fields, username: "updated"),
    False,
  )
  |> user.encode_user_update_me_request
  |> should.equal("{\"username\":\"updated\"}")
}

pub fn visibility_is_only_sent_when_changed_test() {
  let listed = profile()
  let hidden = user.UserFull(..listed, unlisted: True)
  user.ChangeProfile(listed, listed.fields, True)
  |> user.encode_user_update_me_request
  |> should.equal("{\"unlisted\":true}")
  user.ChangeProfile(hidden, hidden.fields, False)
  |> user.encode_user_update_me_request
  |> should.equal("{\"unlisted\":false}")
  user.ChangeProfile(
    hidden,
    user.Fields(..hidden.fields, username: "updated"),
    True,
  )
  |> user.encode_user_update_me_request
  |> should.equal("{\"username\":\"updated\"}")
}

pub fn optional_profile_details_can_be_cleared_independently_test() {
  let current = profile()
  let draft =
    user.Fields(..user.empty_fields, username: current.fields.username)
  user.ChangeProfile(current, draft, False)
  |> user.encode_user_update_me_request
  |> should.equal(
    "{\"email\":\"\",\"firstName\":\"\",\"lastName\":\"\",\"birthday\":\"\"}",
  )
  let changed =
    user.UserUpdateResponse(
      "viewer",
      2,
      None,
      Some(""),
      Some("Pat"),
      None,
      Some(""),
      None,
      False,
    )
  user.saved_profile(current, changed).fields
  |> should.equal(user.Fields("viewer", "", "Pat", "Lee", ""))
}
