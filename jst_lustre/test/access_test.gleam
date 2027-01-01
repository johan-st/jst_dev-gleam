import gleam/json
import gleam/list
import gleam/option.{None, Some}
import gleam/string
import gleam/uri
import gleeunit/should
import lustre/element
import routes
import session
import utils/http
import utils/user
import view/page/access
import view/ui

const page = "{
  \"Tab\":\"people\", \"Subject\":\"admin\", \"Revision\":\"42\",
  \"Problem\":\"\", \"Notice\":\"\", \"Link\":\"\",
  \"CanManage\":true,\"CanAssign\":true,\"CanReadRoles\":true,\"CanRevoke\":true, \"CanDefine\":true, \"CanInvite\":true,
  \"PeopleCount\":2, \"InviteCount\":0, \"RoleCount\":0,
  \"Available\":[\"User\",\"Author\"], \"Catalog\":null, \"Delegations\":null,
  \"People\":[
    {\"ID\":\"admin\",\"Username\":\"owner\",\"Email\":\"owner@example.test\",
     \"Role\":\"\",\"Admin\":true,\"Inactive\":false},
    {\"ID\":\"writer\",\"Username\":\"author\",\"Email\":\"author@example.test\",
     \"Role\":\"Author\",\"Admin\":false,\"Inactive\":false}
  ],
  \"Invites\":null, \"Roles\":null
}"

fn signed_in(subject: String) {
  let assert Ok(auth) =
    json.parse(
      "{\"subject\":\""
        <> subject
        <> "\",\"expiresAt\":1900000000,\"permissions\":[\"user.read\"]}",
      session.session_decoder(),
    )
  auth
}

fn render(model: access.Model, auth: session.Session) {
  access.view(model, auth) |> element.fragment |> element.to_string
}

pub fn private_rows_require_the_same_session_test() {
  let model = access.from_response(page, "")
  list.each(
    [session.Pending, session.Unauthenticated, signed_in("other")],
    fn(auth) {
      render(model, auth) |> string.contains("@example.test") |> should.be_false
    },
  )
  render(model, signed_in("admin"))
  |> string.contains("owner@example.test")
  |> should.be_true
}

pub fn role_form_protects_owner_and_disables_unchanged_roles_test() {
  let model = access.from_response(page, "")
  let session = signed_in("admin")
  let html = render(model, session)
  string.contains(html, "Role for owner") |> should.be_false
  string.contains(html, "Role for author") |> should.be_true
  string.contains(html, "disabled") |> should.be_true
  let #(changed, _) = access.update(model, access.Select("writer", "User"))
  let assert Some(fields) =
    access.change_fields(changed, access.Assign("writer"))
  list.contains(fields, #("role", "User")) |> should.be_true
  list.contains(fields, #("id", "writer")) |> should.be_true
  let html = render(changed, session)
  string.contains(html, "disabled") |> should.be_false
  string.contains(html, "name=\"revision\"") |> should.be_true
  string.contains(html, "value=\"42\"") |> should.be_true
}

pub fn invite_form_requires_a_token_test() {
  let initial = access.empty("https://example.test")
  let #(missing, _) = access.invitation(initial, None)
  render(missing, session.Unauthenticated)
  |> string.contains("/join/accept")
  |> should.be_false
  let #(invite, _) = access.invitation(initial, Some("EXAMPLE"))
  let form = render(invite, session.Unauthenticated)
  string.contains(form, "/join/accept") |> should.be_true
  string.contains(form, "value=\"EXAMPLE\"") |> should.be_true
  list.each(
    ["username", "password", "email", "first_name", "last_name", "birthday"],
    fn(name) {
      string.contains(form, "name=\"" <> name <> "\"") |> should.be_true
    },
  )
  string.contains(form, "type=\"date\"") |> should.be_true
  string.contains(form, "invitation_id") |> should.be_false
  string.contains(form, "@example.test") |> should.be_false
}

pub fn actions_show_catalog_keys_and_distinguish_people_from_templates_test() {
  let data =
    page
    |> string.replace("\"Tab\":\"people\"", "\"Tab\":\"actions\"")
    |> string.replace(
      "\"Catalog\":null",
      "\"Catalog\":[\"article.edit\",\"phos.view\",\"new.permission\"],\"Services\":[{\"Name\":\"Phos\",\"Note\":\"test\",\"Choices\":[{\"Label\":\"View Phos traces\",\"Action\":\"phos.view\",\"User\":\"\",\"Admin\":\"phos.*\",\"Delegate\":\"phos.*\"}]}]",
    )
    |> string.replace(
      "\"Roles\":null",
      "\"Roles\":[{\"Name\":\"Editor\",\"Custom\":false,\"Act\":[\"article.edit\"],\"Delegate\":[]}],
       \"Holders\":[{\"Name\":\"\",\"Act\":[\"article.edit\"],\"Delegate\":[]},
       {\"Name\":\"alex\",\"Act\":[],\"Delegate\":[\"phos.view\"]}]",
    )
  let model = access.from_response(data, "")
  let auth = signed_in("admin")
  let html = render(model, auth)
  list.each(
    [
      "Actions (3)", "article.edit", "phos.view", "new.permission", "You",
      "@alex", "Editor",
    ],
    fn(text) { string.contains(html, text) |> should.be_true },
  )
  string.contains(html, "@example.test") |> should.be_false
  string.contains(render(model, signed_in("other")), "@alex") |> should.be_false
  let #(filtered, _) = access.update(model, access.Search(" PHOS.VIEW "))
  let result = render(filtered, auth)
  string.contains(result, "View Phos traces") |> should.be_true
  string.contains(result, "Manage · phos.*") |> should.be_true
  string.contains(result, "Delegate · phos.*") |> should.be_true
  string.contains(result, "@alex") |> should.be_true
  string.contains(result, "Editor") |> should.be_false
  let assert Ok(#(_, after_name)) = string.split_once(result, "@alex")
  let assert Ok(#(acting, rest)) = string.split_once(after_name, "</td>")
  string.contains(acting, "—") |> should.be_true
  string.contains(rest, "phos.*") |> should.be_true
  let #(empty, _) = access.update(model, access.Search("unrecognized"))
  string.contains(render(empty, auth), "No matching actions") |> should.be_true
}

pub fn service_scopes_and_delegation_test() {
  let data =
    page
    |> string.replace(
      "\"Catalog\":null",
      "\"Catalog\":[\"url.disable\",\"chat.read\"]",
    )
    |> string.replace(
      "\"Delegations\":null",
      "\"Delegations\":[\"url.disable\",\"chat.read\"],\"Services\":[{\"Name\":\"URLs\",\"Note\":\"test\",\"Choices\":[{\"Label\":\"Disable links\",\"Action\":\"url.disable\",\"User\":\"url.{subject}.*\",\"Admin\":\"url.*\",\"Delegate\":\"url.*\"}]}]",
    )
  let builder =
    directory(data, "roles")
    |> send(access.Build(True))
    |> send(access.ExpandAll(True))
  let html = render(builder, signed_in("admin"))
  list.each(
    [
      "URLs Use", "URLs Manage", "Use scope", "Manage scope", "1 action",
      "Use · url.disable · url.{subject}.*", "Manage · url.disable · url.*",
      "Advanced · Delegate", "Delegate · url.disable · url.*",
      "Use · url.{subject}.*", "Restore User defaults",
    ],
    fn(label) { string.contains(html, label) |> should.be_true },
  )
  list.each(["URLs User", "URLs Admin", "Advanced · Delegation"], fn(old) {
    string.contains(html, old) |> should.be_false
  })
  let assert Some(initial) = access.change_fields(builder, access.SaveRole)
  list.contains(initial, #("act", "url.disable")) |> should.be_true
  list.contains(initial, #("wide", "url.disable")) |> should.be_false
  let admin =
    builder
    |> send(access.Preset("URLs", True, True))
    |> send(access.RoleName("Moderator"))
  let review = render(admin, signed_in("admin"))
  string.contains(review, "Manage · url.*") |> should.be_true
  string.contains(review, "Use · url.{subject}.*") |> should.be_false
  let assert Some(fields) = access.change_fields(admin, access.SaveRole)
  list.contains(fields, #("wide", "url.disable")) |> should.be_true
  list.contains(fields, #("delegate", "url.disable")) |> should.be_false
  let next =
    admin
    |> send(access.Choose("delegate", "url.disable", True))
    |> send(access.Preset("URLs", True, False))
  let assert Some(final) = access.change_fields(next, access.SaveRole)
  list.contains(final, #("delegate", "url.disable")) |> should.be_true
  list.contains(final, #("wide", "url.disable")) |> should.be_false
  list.contains(final, #("act", "url.disable")) |> should.be_true
}

pub fn access_routes_round_trip_query_and_history_test() {
  list.each(
    [routes.People, routes.Roles, routes.Invites, routes.Actions],
    fn(tab) {
      let route = routes.Access(tab)
      routes.to_uri(route) |> routes.from_uri |> should.equal(route)
    },
  )
  let assert Ok(first) = uri.parse("/admin/users?tab=roles&saved=1")
  routes.from_uri(first) |> should.equal(routes.Access(routes.Roles))
  let assert Ok(other) = uri.parse("/admin/users?tab=unknown")
  routes.from_uri(other) |> should.equal(routes.Access(routes.People))
}

pub fn access_deep_link_waits_for_an_authorized_session_test() {
  let assert Ok(member) =
    json.parse(
      "{\"subject\":\"member\",\"expiresAt\":1900000000,\"permissions\":[\"profile.read\"]}",
      session.session_decoder(),
    )
  let screen =
    access.empty("https://example.test") |> access.select_tab("roles")
  list.each([session.Pending, session.Unauthenticated, member], fn(auth) {
    let #(unchanged, _) = access.load(screen, auth)
    unchanged |> should.equal(screen)
    access.can_open(auth) |> should.be_false
  })
  let prompt =
    ui.sign_in_required("manage users and roles", Nil) |> element.to_string
  string.contains(prompt, "Sign in") |> should.be_true
  string.contains(prompt, "href=") |> should.be_false
  let auth = signed_in("admin")
  let #(opening, _) = access.load(screen, auth)
  let #(loaded, _) = access.update(opening, access.Snapshot(1, "admin", page))
  render(loaded, auth) |> string.contains("New role") |> should.be_true
}

pub fn one_directory_for_all_tabs_test() {
  let auth = signed_in("admin")
  let #(opening, _) = access.load(access.empty("http://localhost"), auth)
  let roles = access.select_tab(opening, "roles")
  let #(loaded, _) = access.update(roles, access.Snapshot(1, "admin", page))
  render(loaded, auth) |> string.contains("New role") |> should.be_true
  let #(people, _) = access.load(access.select_tab(loaded, "people"), auth)
  render(people, auth)
  |> string.contains("owner@example.test")
  |> should.be_true
  let #(searched, _) = access.update(people, access.Search("author"))
  let actions = access.select_tab(searched, "actions")
  render(actions, auth) |> string.contains("Find an action") |> should.be_true
  render(actions, auth) |> string.contains("author") |> should.be_false
  render(access.select_tab(actions, "invites"), auth)
  |> string.contains("Create link")
  |> should.be_true
  // A single subscription is still active after all four transitions.
  let newer = string.replace(page, "owner@example.test", "updated@example.test")
  let #(updated, _) = access.update(actions, access.Snapshot(1, "admin", newer))
  render(access.select_tab(updated, "people"), auth)
  |> string.contains("updated@example.test")
  |> should.be_true
}

pub fn access_feed_rejects_stale_frames_and_clears_on_revocation_test() {
  let auth = signed_in("admin")
  let #(opening, _) = access.load(access.empty("http://localhost"), auth)
  let updated =
    page |> string.replace("42", "43") |> string.replace("owner@", "new@")
  let #(current, _) =
    access.update(opening, access.Snapshot(1, "admin", updated))
  let #(older, _) = access.update(current, access.Snapshot(1, "admin", page))
  render(older, auth) |> string.contains("new@example.test") |> should.be_true
  let #(denied, _) = access.update(older, access.Disconnected(1, True))
  render(denied, auth) |> string.contains("@example.test") |> should.be_false
  let #(next, _) = access.load(access.clear(older), auth)
  let #(late, _) = access.update(next, access.Snapshot(1, "admin", page))
  render(late, auth) |> string.contains("@example.test") |> should.be_false
  let #(wrong, _) = access.update(opening, access.Snapshot(1, "other", page))
  render(wrong, auth) |> string.contains("@example.test") |> should.be_false
}

pub fn permissions_limit_available_tabs_test() {
  let limited =
    page
    |> string.replace(
      "\"CanManage\":true,\"CanAssign\":true,\"CanReadRoles\":true,\"CanRevoke\":true",
      "\"CanManage\":false",
    )
    |> string.replace("\"CanInvite\":true", "\"CanInvite\":false")
    |> access.from_response("")
  let html = render(access.select_tab(limited, "people"), signed_in("admin"))
  string.contains(html, "New role") |> should.be_true
  string.contains(html, "Find people") |> should.be_false
  string.contains(html, "Invitations (") |> should.be_false
}

fn send(model: access.Model, msg: access.Msg) -> access.Model {
  let #(next, _) = access.update(model, msg)
  next
}

fn directory(data: String, tab: String) -> access.Model {
  let #(model, _) =
    access.load(access.empty("http://localhost"), signed_in("admin"))
  model |> access.select_tab(tab) |> send(access.Snapshot(1, "admin", data))
}

fn with_grants() -> String {
  page
  |> string.replace(
    "\"Catalog\":null",
    "\"Catalog\":[\"article.edit\",\"phos.view\"]",
  )
  |> string.replace(
    "\"Delegations\":null",
    "\"Delegations\":[\"article.edit\",\"phos.view\"]",
  )
  |> string.replace(
    "\"Roles\":null",
    "\"Roles\":[{\"Name\":\"Author\",\"Custom\":false,\"Act\":[\"article.edit\"],\"Delegate\":[]}]",
  )
}

pub fn invitation_uses_latest_model_values_and_revision_test() {
  let data = with_grants()
  let edited =
    directory(data, "invites")
    |> send(access.InvitationId("  Member-042 "))
    |> send(access.InviteRole("Author"))
  // No render between input and submission.
  let assert Some(fields) = access.change_fields(edited, access.IssueInvite)
  list.contains(fields, #("role", "Author")) |> should.be_true
  list.contains(fields, #("invitation_id", "Member-042")) |> should.be_true
  list.key_find(fields, "email") |> should.equal(Error(Nil))
  let updated = data |> string.replace("42", "43")
  let refreshed =
    edited
    |> access.select_tab("people")
    |> send(access.Snapshot(1, "admin", updated))
    |> access.select_tab("invites")
  let assert Some(latest) = access.change_fields(refreshed, access.IssueInvite)
  list.contains(latest, #("role", "Author")) |> should.be_true
  list.contains(latest, #("invitation_id", "Member-042")) |> should.be_true
  list.contains(latest, #("revision", "43")) |> should.be_true
  send(refreshed, access.Submit(access.IssueInvite, "42"))
  |> should.equal(refreshed)
  let changed =
    string.replace(
      updated,
      "\"Act\":[\"article.edit\"]",
      "\"Act\":[\"phos.view\"]",
    )
  let invalid = send(refreshed, access.Snapshot(1, "admin", changed))
  access.change_fields(invalid, access.IssueInvite) |> should.equal(None)
  render(invalid, signed_in("admin"))
  |> string.contains("Choose a role")
  |> should.be_true
  access.change_fields(access.clear(edited), access.IssueInvite)
  |> should.equal(None)
}

pub fn no_implicit_first_role_when_member_is_unavailable_test() {
  let data = string.replace(page, "[\"User\",\"Author\"]", "[\"Admin\"]")
  let model = directory(data, "invites") |> send(access.InvitationId("A-1"))
  access.change_fields(model, access.IssueInvite) |> should.equal(None)
  let html = render(model, signed_in("admin"))
  string.contains(html, "Choose a role") |> should.be_true
  string.contains(html, "disabled") |> should.be_true
}

pub fn panel_state_follows_the_resource_across_filters_and_live_updates_test() {
  let data = with_grants()
  let open_role = access.TogglePanel(access.RolePanel("Author"))
  let open_action = access.TogglePanel(access.ActionPanel("phos.view"))
  let auth = signed_in("admin")
  let roles = directory(data, "roles") |> send(open_role)
  let actions = roles |> access.select_tab("actions") |> send(open_action)
  let filtered = send(actions, access.Search("edit"))
  render(filtered, auth) |> string.contains("<details open") |> should.be_false
  let refreshed =
    filtered
    |> send(access.Snapshot(1, "admin", string.replace(data, "42", "43")))
    |> send(access.Search(""))
  render(refreshed, auth) |> string.contains("<details open") |> should.be_true
  let back = access.select_tab(refreshed, "roles")
  render(back, auth) |> string.contains("<details open") |> should.be_true
  render(send(back, open_role), auth)
  |> string.contains("<details open")
  |> should.be_false
}

pub fn permission_checks_survive_updates_and_drop_withdrawn_grants_test() {
  let data = with_grants()
  let draft =
    directory(data, "roles")
    |> send(access.Build(True))
    |> send(access.RoleName("Test Editor"))
    |> send(access.Choose("act", "article.edit", True))
    |> send(access.Choose("act", "phos.view", True))
    |> send(access.Choose("delegate", "article.edit", True))
    |> send(access.Choose("delegate", "phos.view", True))
    |> send(access.Choose("delegate", "phos.view", False))
    |> send(access.Snapshot(1, "admin", data))
  let assert Some(fields) = access.change_fields(draft, access.SaveRole)
  list.contains(fields, #("role", "Test Editor")) |> should.be_true
  list.contains(fields, #("act", "phos.view")) |> should.be_true
  list.contains(fields, #("delegate", "phos.view")) |> should.be_false
  list.contains(fields, #("act", "article.edit")) |> should.be_true
  list.contains(fields, #("delegate", "article.edit")) |> should.be_true
  let restricted =
    data
    |> string.replace("42", "43")
    |> string.replace(
      "\"Delegations\":[\"article.edit\",\"phos.view\"]",
      "\"Delegations\":[\"phos.view\"]",
    )
  let next = draft |> send(access.Snapshot(1, "admin", restricted))
  let assert Some(remaining) = access.change_fields(next, access.SaveRole)
  list.contains(remaining, #("act", "phos.view")) |> should.be_true
  list.contains(remaining, #("act", "article.edit")) |> should.be_false
  list.contains(remaining, #("delegate", "article.edit")) |> should.be_false
  next
  |> send(access.Build(False))
  |> access.change_fields(access.SaveRole)
  |> should.equal(None)
}

pub fn private_join_fields_clear_with_the_screen_test() {
  let #(initial, _) =
    access.invitation(access.empty("http://localhost"), Some("EXAMPLE"))
  let edited =
    initial
    |> send(access.JoinField(user.Email("first@example.test")))
    |> send(access.JoinField(user.Username("example-name")))
    |> send(access.JoinField(user.FirstName("Sam")))
    |> send(access.JoinField(user.LastName("Example")))
    |> send(access.JoinField(user.Birthday("2001-02-03")))
    |> send(access.Password("one-use-only"))
  let html = render(edited, session.Unauthenticated)
  string.contains(html, "example-name") |> should.be_true
  let cleared = render(access.clear(edited), session.Unauthenticated)
  list.each(
    [
      "first@example.test", "example-name", "Sam", "Example", "2001-02-03",
      "one-use-only", "EXAMPLE",
    ],
    fn(value) { string.contains(cleared, value) |> should.be_false },
  )
}

pub fn short_password_blocks_join_until_corrected_test() {
  let #(initial, _) =
    access.invitation(access.empty("http://localhost"), Some("SECRET"))
  let named = initial |> send(access.JoinField(user.Username("typed-name")))
  let html = fn(model) { render(model, session.Unauthenticated) }
  string.contains(html(named), "disabled") |> should.be_true
  list.each(
    [
      #("short", "Add 3 more characters"),
      #("12345!å", "Add 1 more character."),
      #("123456🔑", "Add 1 more character."),
      #("abcdefgh", "Add a number and a special character."),
      #("abcdefg!", "Add a number."),
      #("abcdefg1", "Add a special character"),
      #("abcdef 1", "Add a special character"),
      #(string.repeat("å", 129), "Password too long"),
    ],
    fn(pair) {
      let #(value, problem) = pair
      let edited = named |> send(access.Password(value))
      let markup = html(edited)
      string.contains(markup, problem) |> should.be_true
      string.contains(markup, "aria-describedby=\"password-error\"")
      |> should.be_true
      string.contains(markup, "disabled") |> should.be_true
      send(edited, access.Accept) |> should.equal(edited)
      let corrected = send(edited, access.Password("123456+å"))
      string.contains(html(corrected), "disabled") |> should.be_false
      string.contains(html(corrected), "password-error") |> should.be_false
      string.contains(html(send(corrected, access.Accept)), "disabled")
      |> should.be_true
    },
  )
}

pub fn join_retry_clears_password_and_terminal_errors_clear_the_form_test() {
  let #(initial, _) =
    access.invitation(access.empty("http://localhost"), Some("SECRET"))
  let rejected = fn(model, status, retry) {
    let response =
      page
      |> string.replace("\"people\"", "\"join\"")
      |> string.replace(
        "\"Problem\":\"\"",
        "\"Problem\":\"Try again. Reference ABC123.\",\"RetryJoin\":" <> retry,
      )
    model
    |> send(access.Password("one-use-only1"))
    |> send(access.Accept)
    |> send(access.Received(
      1,
      "",
      None,
      Error(http.OtherError(status, response)),
    ))
    |> render(session.Unauthenticated)
  }
  let edited = initial |> send(access.JoinField(user.Username("typed-name")))
  list.each([400, 409, 503], fn(status) {
    let html = rejected(edited, status, "true")
    string.contains(html, "Reference ABC123") |> should.be_true
    string.contains(html, "typed-name") |> should.be_true
    string.contains(html, "Create account") |> should.be_true
    string.contains(html, "one-use-only1") |> should.be_false
  })
  list.each([400, 403, 503], fn(status) {
    let html = rejected(edited, status, "false")
    string.contains(html, "Reference ABC123") |> should.be_true
    list.each(
      ["SECRET", "typed-name", "one-use-only", "Create account"],
      fn(text) { string.contains(html, text) |> should.be_false },
    )
  })
}

pub fn form_encoding_keeps_literal_plus_signs_and_repeated_choices_test() {
  access.encode_form([
    #("email", "test+tag@example.test"),
    #("password", "a++b & c=42%"),
    #("act", "phos.view"),
    #("act", "article.edit"),
  ])
  |> should.equal(
    "email=test%2Btag%40example.test&password=a%2B%2Bb%20%26%20c%3D42%25&act=phos.view&act=article.edit",
  )
}

pub fn retained_grants_require_an_explicit_choice_test() {
  let data =
    string.replace(
      page,
      "\"Role\":\"Author\"",
      "\"Role\":\"\",\"Individual\":true",
    )
  let model = access.from_response(data, "")
  let html = render(model, signed_in("admin"))
  string.contains(html, "Keep individual grants") |> should.be_true
  string.contains(html, "Bootstrap operator") |> should.be_true
  access.change_fields(model, access.Assign("writer")) |> should.equal(None)
  let #(picked, _) = access.update(model, access.Select("writer", "User"))
  let assert Some(fields) =
    access.change_fields(picked, access.Assign("writer"))
  list.contains(fields, #("role", "User")) |> should.be_true
  let #(removed, _) = access.update(model, access.Select("writer", ""))
  let assert Some(fields) =
    access.change_fields(removed, access.Assign("writer"))
  list.contains(fields, #("role", "")) |> should.be_true
}

pub fn default_invitation_uses_user_test() {
  let initial = directory(page, "invites")
  let html = render(initial, signed_in("admin"))
  string.contains(html, "name=\"invitation_id\"") |> should.be_true
  string.contains(html, "name=\"email\"") |> should.be_false
  access.change_fields(initial, access.IssueInvite) |> should.equal(None)
  let model = send(initial, access.InvitationId("A-1"))
  let assert Some(fields) = access.change_fields(model, access.IssueInvite)
  list.contains(fields, #("role", "User")) |> should.be_true
}

pub fn invitation_id_is_private_and_searchable_in_people_test() {
  let data =
    string.replace(
      page,
      "\"ID\":\"writer\"",
      "\"ID\":\"writer\",\"InvitationID\":\"Member-042\"",
    )
  let model = directory(data, "people") |> send(access.Search(" mEMBER-04 "))
  let auth = signed_in("admin")
  let html = render(model, auth)
  string.contains(html, "Invitation ID · Member-042") |> should.be_true
  string.contains(html, "author@example.test") |> should.be_true
  string.contains(html, "owner@example.test") |> should.be_false
  render(model, signed_in("other"))
  |> string.contains("Member-042")
  |> should.be_false
  render(access.clear(model), auth)
  |> string.contains("Member-042")
  |> should.be_false
}

pub fn invitation_receipt_survives_same_revision_and_legacy_links_stay_visible_test() {
  let data =
    string.replace(
      page,
      "\"Invites\":null",
      "\"Invites\":[
        {\"ID\":\"new\",\"InvitationID\":\"A-1\",\"Email\":\"\",\"Role\":\"User\",\"Expires\":\"later\"},
        {\"ID\":\"old\",\"Email\":\"old@example.test\",\"Role\":\"User\",\"Expires\":\"later\"}
      ]",
    )
  let receipt =
    string.replace(data, "\"Tab\":\"people\"", "\"Tab\":\"invites\"")
    |> string.replace(
      "\"Link\":\"\"",
      "\"Link\":\"/join#SECRET\",\"IssuedInvitationID\":\"A-1\"",
    )
  let auth = signed_in("admin")
  let model =
    directory(page, "invites")
    |> send(access.InvitationId("A-1"))
    |> send(access.Submit(access.IssueInvite, "42"))
    |> send(access.Received(1, "admin", Some(access.IssueInvite), Ok(receipt)))
    |> send(access.Snapshot(1, "admin", data))
  let html = render(model, auth)
  string.contains(html, "/join#SECRET") |> should.be_true
  string.contains(html, "old@example.test") |> should.be_true
  string.split(html, "Invitation ID · A-1") |> list.length |> should.equal(3)
  access.change_fields(model, access.IssueInvite) |> should.equal(None)
  render(access.select_tab(model, "people"), auth)
  |> string.contains("SECRET")
  |> should.be_false
}
