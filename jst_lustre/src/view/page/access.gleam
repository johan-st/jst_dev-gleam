//// One private directory in the site's Lustre model. Scion checks every read
//// and write. Invitation fragments are never persisted.

import gleam/bool
import gleam/dict.{type Dict}
import gleam/dynamic/decode.{type Decoder}
import gleam/http as gleam_http
import gleam/http/request
import gleam/int
import gleam/json
import gleam/list
import gleam/option.{type Option, None, Some}
import gleam/result
import gleam/set.{type Set}
import gleam/string
import gleam/uri
import lustre/attribute as attr
import lustre/effect.{type Effect}
import lustre/element.{type Element}
import lustre/element/html
import routes
import session
import utils/dom_utils
import utils/http
import view/ui

type Person {
  Person(
    id: String,
    username: String,
    email: String,
    role: String,
    admin: Bool,
    inactive: Bool,
  )
}

type Invite {
  Invite(id: String, email: String, role: String, expires: String)
}

type Role {
  Role(name: String, act: List(String), delegations: List(String), custom: Bool)
}

type Holder {
  Holder(name: String, act: List(String), delegations: List(String))
}

type Page {
  Page(
    tab: String,
    subject: String,
    revision: String,
    problem: String,
    notice: String,
    link: String,
    can_manage: Bool,
    can_invite: Bool,
    can_define: Bool,
    people_count: Int,
    invite_count: Int,
    role_count: Int,
    available: List(String),
    catalog: List(String),
    delegations: List(String),
    people: List(Person),
    invites: List(Invite),
    roles: List(Role),
    holders: List(Holder),
  )
}

/// Keep private data in memory for the active screen only. A generation
/// prevents an old response from restoring data after logout or navigation.
pub opaque type Model {
  Model(
    origin: String,
    screen: ScreenState,
    tab: String,
    generation: Int,
    pending: Bool,
    watching: Bool,
  )
}

type JoinDraft {
  JoinDraft(token: String, email: String, username: String, password: String)
}

type InviteDraft {
  InviteDraft(email: String, role: String)
}

type RoleDraft {
  RoleDraft(name: String, checks: Set(#(String, String)))
}

/// Identify panels by resource, independent of filtering and list order.
pub type Panel {
  RolePanel(String)
  ActionPanel(String)
}

type ScreenState {
  Empty
  Invitation(JoinDraft)
  Denied
  Invalid
  Screen(
    page: Page,
    query: String,
    selected: Dict(String, String),
    invite: InviteDraft,
    builder: Option(RoleDraft),
    expanded: Set(Panel),
    copied: Option(Bool),
  )
}

/// Identify a write without capturing editable values in the rendered form.
pub type Change {
  Assign(id: String)
  IssueInvite
  CancelInvite(String)
  SaveRole
  RemoveRole(String)
}

pub type Msg {
  Search(String)
  Select(String, String)
  Email(String)
  Username(String)
  Password(String)
  InviteRole(String)
  TogglePanel(Panel)
  Build(Bool)
  RoleName(String)
  Choose(String, String, Bool)
  Copy
  Copied(Bool)
  Accept
  Submit(Change, String)
  Received(Int, String, Option(Change), Result(String, http.HttpError))
  Snapshot(Int, String, String)
  Disconnected(Int, Bool)
  Retry
}

@external(javascript, "../../app.ffi.mjs", "copy_field")
fn copy_field(id: String, value: String, done: fn(Bool) -> Nil) -> Nil

@external(javascript, "../../app.ffi.mjs", "strip_invite")
fn strip_invite() -> Nil

/// Handle a pasted link or browser history without reloading the document.
pub fn invitation(
  model: Model,
  fragment: Option(String),
) -> #(Model, Effect(Msg)) {
  let token = option.unwrap(fragment, "")
  #(
    Model(
      ..clear(model),
      tab: "join",
      screen: Invitation(JoinDraft(token, "", "", "")),
    ),
    effect.from(fn(_) { strip_invite() }),
  )
}

/// Start without any directory data.
pub fn empty(origin: String) -> Model {
  Model(origin, Empty, "people", 0, False, False)
}

/// Drop private data and invalidate any outstanding request.
pub fn clear(model: Model) -> Model {
  Model(..empty(model.origin), generation: model.generation + 1)
}

/// Parse the private snapshot or a form response.
pub fn from_response(data: String, origin: String) -> Model {
  case json.parse(data, page_decoder()) {
    Error(_) -> Model(..empty(origin), screen: Invalid)
    Ok(page) -> {
      let link = case page.link {
        "" -> ""
        path -> origin <> path
      }
      let role = case list.contains(page.available, "Member") {
        True -> "Member"
        False -> ""
      }
      let screen =
        Screen(
          Page(..page, link:),
          "",
          dict.new(),
          InviteDraft("", role),
          None,
          set.new(),
          None,
        )
      Model(..empty(origin), screen:, tab: page.tab)
    }
  }
}

fn allowed_tab(page: Page, tab: String) -> String {
  case tab {
    "actions" | "roles" -> tab
    "people" if page.can_manage -> tab
    _ if page.can_manage || page.can_invite -> "invites"
    _ -> "roles"
  }
}

/// Navigation changes the view immediately, even during a background read.
pub fn select_tab(model: Model, tab: String) -> Model {
  case model.screen {
    Screen(page:, ..) as screen -> {
      let next = allowed_tab(page, tab)
      case next == page.tab {
        True -> Model(..model, tab: next)
        False -> {
          let page = Page(..page, tab: next, problem: "", notice: "", link: "")
          Model(
            ..model,
            tab: next,
            screen: Screen(..screen, page:, query: "", copied: None),
          )
        }
      }
    }
    _ -> Model(..model, tab:)
  }
}

@external(javascript, "../../app.ffi.mjs", "watch_access")
fn watch_access(
  tab: String,
  receive: fn(String) -> Nil,
  failed: fn(Bool) -> Nil,
) -> Nil

@external(javascript, "../../app.ffi.mjs", "stop_access")
fn stop_access() -> Nil

/// Use the session to decide whether to show the menu and open the stream.
/// The server verifies the grant for every projection and every write.
pub fn can_open(auth: session.Session) -> Bool {
  session.permission_any(auth, ["users.manage", "users.invite", "roles.manage"])
}

/// One subscription per visit. Switching tabs never restarts it.
pub fn load(model: Model, auth: session.Session) -> #(Model, Effect(Msg)) {
  case session.subject(auth), model.watching || !can_open(auth), model.screen {
    _, _, Denied | _, _, Invalid -> #(model, effect.none())
    Some(id), False, _ -> {
      let generation = model.generation + 1
      #(
        Model(..model, generation:, watching: True),
        effect.from(fn(dispatch) {
          watch_access(
            model.tab,
            fn(data) { dispatch(Snapshot(generation, id, data)) },
            fn(denied) { dispatch(Disconnected(generation, denied)) },
          )
        }),
      )
    }
    _, _, _ -> #(model, effect.none())
  }
}

/// Close the private feed on logout, a scope change or leaving administration.
pub fn with_cleanup(
  before: Model,
  after: Model,
  effects: Effect(msg),
) -> Effect(msg) {
  case before.watching && !after.watching {
    True -> effect.batch([effects, effect.from(fn(_) { stop_access() })])
    False -> effects
  }
}

fn metadata(page: Page, change: Change) -> List(#(String, String)) {
  let #(op, target) = case change {
    Assign(id) -> #("assign", [#("id", id)])
    IssueInvite -> #("invite", [])
    CancelInvite(id) -> #("cancel", [#("id", id)])
    SaveRole -> #("role", [])
    RemoveRole(role) -> #("remove", [#("role", role)])
  }
  [#("op", op), #("revision", page.revision), ..target]
}

fn selected_role(
  selected: Dict(String, String),
  id: String,
  current: String,
) -> String {
  case dict.get(selected, id) {
    Ok(value) -> value
    Error(_) -> current
  }
}

/// Resolve editable values at dispatch time. Input and submit can both
/// arrive before the next paint, when the rendered form is one edit behind.
pub fn change_fields(
  model: Model,
  change: Change,
) -> Option(List(#(String, String))) {
  case model.screen {
    Screen(page:, selected:, invite:, builder:, ..) -> {
      let fixed = metadata(page, change)
      case change {
        Assign(id) ->
          case list.find(page.people, fn(person) { person.id == id }) {
            Ok(person) ->
              Some([
                #("role", selected_role(selected, id, person.role)),
                ..fixed
              ])
            Error(_) -> None
          }
        IssueInvite ->
          case list.contains(page.available, invite.role) {
            True ->
              Some([#("email", invite.email), #("role", invite.role), ..fixed])
            False -> None
          }
        SaveRole ->
          case builder {
            Some(draft) ->
              Some([
                #("role", draft.name),
                ..list.append(set.to_list(draft.checks), fixed)
              ])
            None -> None
          }
        CancelInvite(_) | RemoveRole(_) -> Some(fixed)
      }
    }
    _ -> None
  }
}

/// Form decoders read "+" as a space. The URI encoder leaves literal
/// plus signs intact on JavaScript, including those in emails and passwords.
pub fn encode_form(fields: List(#(String, String))) -> String {
  uri.query_to_string(fields) |> string.replace("+", "%2B")
}

fn submit(
  model: Model,
  id: String,
  change: Option(Change),
  data: List(#(String, String)),
) -> #(Model, Effect(Msg)) {
  let url =
    model.origin
    <> case model.tab {
      "join" -> "/join/accept"
      _ -> "/admin/users/data?tab=" <> model.tab
    }
  let expect = http.expect_text(Received(model.generation, id, change, _))
  case request.to(url) {
    Error(_) -> #(Model(..model, screen: Invalid), effect.none())
    Ok(req) -> #(
      Model(..model, pending: True),
      req
        |> request.set_method(gleam_http.Post)
        |> request.set_header("Accept", "application/json")
        |> request.set_header(
          "Content-Type",
          "application/x-www-form-urlencoded",
        )
        |> request.set_body(encode_form(data))
        |> http.send(expect),
    )
  }
}

fn receive(
  model: Model,
  id: String,
  data: String,
  saved: Option(Change),
) -> Model {
  let response = from_response(data, model.origin)
  case response.screen {
    Screen(page:, ..) if page.tab == "join" && model.tab == "join" ->
      Model(..model, screen: response.screen)
    Screen(page:, ..) if page.subject == id && page.tab != "join" -> {
      let next = select_tab(Model(..model, screen: response.screen), model.tab)
      Model(..next, screen: refresh(model.screen, next.screen, saved))
    }
    _ -> Model(..clear(model), tab: model.tab, screen: Invalid)
  }
}

// A delayed stream frame must not roll back a completed POST.
fn older(old: Page, fresh: Page) -> Bool {
  case int.parse(old.revision), int.parse(fresh.revision) {
    Ok(a), Ok(b) -> a > b
    _, _ -> False
  }
}

// Keep drafts and expansion by resource. Never silently change which
// permissions an invitation or assignment would grant.
fn refresh(
  previous: ScreenState,
  incoming: ScreenState,
  saved: Option(Change),
) -> ScreenState {
  case previous, incoming {
    Screen(page: old, ..) as before, Screen(page: fresh, ..) as after
      if old.subject == fresh.subject
    -> {
      use <- bool.guard(older(old, fresh), previous)
      let same = old.revision == fresh.revision
      let page = case
        same && fresh.problem == "" && fresh.notice == "" && fresh.link == ""
      {
        True ->
          Page(
            ..fresh,
            link: old.link,
            notice: old.notice,
            problem: old.problem,
          )
        False -> fresh
      }
      let invite = case fresh.can_invite && saved != Some(IssueInvite) {
        False -> after.invite
        True ->
          case unchanged_role(old, fresh, before.invite.role) {
            True -> before.invite
            False -> InviteDraft(..before.invite, role: "")
          }
      }
      let builder = case before.builder {
        Some(draft) if fresh.can_define && saved != Some(SaveRole) -> {
          let checks =
            set.filter(draft.checks, fn(choice) {
              list.contains(fresh.delegations, choice.1)
              && list.contains(fresh.catalog, choice.1)
            })
          Some(RoleDraft(..draft, checks:))
        }
        _ -> None
      }
      let expanded =
        set.filter(before.expanded, fn(panel) {
          case panel {
            ActionPanel(key) -> list.contains(page.catalog, key)
            RolePanel(name) ->
              list.any(page.roles, fn(role) { role.name == name })
          }
        })
      let selected =
        dict.filter(before.selected, fn(id, role) {
          let person = fn(p: Person) { p.id == id }
          let current = list.find(page.people, person)
          page.can_manage
          && result.is_ok(current)
          && list.find(old.people, person) == current
          && { role == "" || unchanged_role(old, fresh, role) }
          && case saved {
            Some(Assign(target)) -> target != id
            _ -> True
          }
        })
      let copied = case page.link == old.link && page.link != "" {
        True -> before.copied
        False -> None
      }
      Screen(page, before.query, selected, invite, builder, expanded, copied)
    }
    _, _ -> incoming
  }
}

fn unchanged_role(old: Page, fresh: Page, name: String) -> Bool {
  let matching = fn(role: Role) { role.name == name }
  list.contains(fresh.available, name)
  && list.find(old.roles, matching) == list.find(fresh.roles, matching)
}

fn rows(item: Decoder(a)) -> Decoder(List(a)) {
  decode.optional(decode.list(item))
  |> decode.map(fn(items) { option.unwrap(items, []) })
}

fn person_decoder() -> Decoder(Person) {
  use id <- decode.field("ID", decode.string)
  use username <- decode.field("Username", decode.string)
  use email <- decode.field("Email", decode.string)
  use role <- decode.field("Role", decode.string)
  use admin <- decode.field("Admin", decode.bool)
  use inactive <- decode.field("Inactive", decode.bool)
  decode.success(Person(id, username, email, role, admin, inactive))
}

fn invite_decoder() -> Decoder(Invite) {
  use id <- decode.field("ID", decode.string)
  use email <- decode.field("Email", decode.string)
  use role <- decode.field("Role", decode.string)
  use expires <- decode.field("Expires", decode.string)
  decode.success(Invite(id, email, role, expires))
}

fn role_decoder() -> Decoder(Role) {
  use name <- decode.field("Name", decode.string)
  use act <- decode.field("Act", rows(decode.string))
  use delegations <- decode.field("Delegate", rows(decode.string))
  use custom <- decode.field("Custom", decode.bool)
  decode.success(Role(name, act, delegations, custom))
}

fn holder_decoder() -> Decoder(Holder) {
  use name <- decode.field("Name", decode.string)
  use act <- decode.field("Act", rows(decode.string))
  use delegations <- decode.field("Delegate", rows(decode.string))
  decode.success(Holder(name, act, delegations))
}

fn page_decoder() -> Decoder(Page) {
  use tab <- decode.field("Tab", decode.string)
  use subject <- decode.field("Subject", decode.string)
  use revision <- decode.field("Revision", decode.string)
  use problem <- decode.field("Problem", decode.string)
  use notice <- decode.field("Notice", decode.string)
  use link <- decode.field("Link", decode.string)
  use manage <- decode.field("CanManage", decode.bool)
  use invite <- decode.field("CanInvite", decode.bool)
  use define <- decode.field("CanDefine", decode.bool)
  use people_count <- decode.field("PeopleCount", decode.int)
  use invite_count <- decode.field("InviteCount", decode.int)
  use role_count <- decode.field("RoleCount", decode.int)
  use available <- decode.field("Available", rows(decode.string))
  use catalog <- decode.field("Catalog", rows(decode.string))
  use delegations <- decode.field("Delegations", rows(decode.string))
  use people <- decode.field("People", rows(person_decoder()))
  use invites <- decode.field("Invites", rows(invite_decoder()))
  use roles <- decode.field("Roles", rows(role_decoder()))
  use holders <- decode.optional_field("Holders", [], rows(holder_decoder()))
  decode.success(Page(
    tab,
    subject,
    revision,
    problem,
    notice,
    link,
    manage,
    invite,
    define,
    people_count,
    invite_count,
    role_count,
    available,
    catalog,
    delegations,
    people,
    invites,
    roles,
    holders,
  ))
}

fn membership(items: Set(a), item: a, enabled: Bool) -> Set(a) {
  case enabled {
    True -> set.insert(items, item)
    False -> set.delete(items, item)
  }
}

/// Dispatch form writes through the same revision-checked Go boundary.
pub fn update(model: Model, msg: Msg) -> #(Model, Effect(Msg)) {
  case msg, model.screen {
    Snapshot(generation, id, data), _
      if generation == model.generation && model.watching
    -> #(receive(model, id, data, None), effect.none())
    Disconnected(generation, denied), _
      if generation == model.generation && model.watching
    -> {
      let next =
        Model(..clear(model), tab: model.tab, screen: case denied {
          True -> Denied
          False -> Invalid
        })
      #(next, effect.none())
    }
    Received(generation, subject, change, result), _
      if generation == model.generation && model.pending
    -> {
      let model = Model(..model, pending: False)
      let next = case result {
        Ok(data) -> receive(model, subject, data, change)
        Error(http.OtherError(400, data)) | Error(http.OtherError(409, data)) ->
          receive(model, subject, data, None)
        Error(http.Unauthorized) | Error(http.OtherError(403, _)) ->
          Model(..clear(model), tab: model.tab, screen: Denied)
        Error(_) -> Model(..clear(model), tab: model.tab, screen: Invalid)
      }
      #(next, effect.none())
    }
    Accept, Invitation(fields) if !model.pending && fields.token != "" ->
      submit(model, "", None, [
        #("token", fields.token),
        #("email", fields.email),
        #("username", fields.username),
        #("password", fields.password),
      ])
    Submit(change, revision), Screen(page:, ..)
      if !model.pending && revision == page.revision
    ->
      case change_fields(model, change) {
        Some(body) -> submit(model, page.subject, Some(change), body)
        None -> #(model, effect.none())
      }
    Retry, _ -> #(Model(..clear(model), tab: model.tab), effect.none())
    Search(query), Screen(..) as screen -> #(
      Model(..model, screen: Screen(..screen, query:)),
      effect.none(),
    )
    Select(id, role), Screen(..) as screen -> #(
      Model(
        ..model,
        screen: Screen(
          ..screen,
          selected: dict.insert(screen.selected, id, role),
        ),
      ),
      effect.none(),
    )
    Email(email), Invitation(fields) -> #(
      Model(..model, screen: Invitation(JoinDraft(..fields, email:))),
      effect.none(),
    )
    Username(username), Invitation(fields) -> #(
      Model(..model, screen: Invitation(JoinDraft(..fields, username:))),
      effect.none(),
    )
    Password(password), Invitation(fields) -> #(
      Model(..model, screen: Invitation(JoinDraft(..fields, password:))),
      effect.none(),
    )
    Email(email), Screen(invite:, ..) as screen -> #(
      Model(
        ..model,
        screen: Screen(..screen, invite: InviteDraft(..invite, email:)),
      ),
      effect.none(),
    )
    InviteRole(role), Screen(invite:, ..) as screen -> #(
      Model(
        ..model,
        screen: Screen(..screen, invite: InviteDraft(..invite, role:)),
      ),
      effect.none(),
    )
    TogglePanel(panel), Screen(expanded:, ..) as screen -> {
      let expanded = membership(expanded, panel, !set.contains(expanded, panel))
      #(Model(..model, screen: Screen(..screen, expanded:)), effect.none())
    }
    RoleName(name), Screen(builder: Some(draft), ..) as screen -> #(
      Model(
        ..model,
        screen: Screen(..screen, builder: Some(RoleDraft(..draft, name:))),
      ),
      effect.none(),
    )
    Choose(field, key, checked),
      Screen(
        page:,
        builder: Some(draft),
        ..,
      ) as screen
    -> {
      let enabled = checked && list.contains(page.delegations, key)
      let checks = membership(draft.checks, #(field, key), enabled)
      #(
        Model(
          ..model,
          screen: Screen(..screen, builder: Some(RoleDraft(..draft, checks:))),
        ),
        effect.none(),
      )
    }
    Build(open), Screen(..) as screen -> #(
      Model(
        ..model,
        screen: Screen(..screen, builder: case open {
          True -> Some(RoleDraft("", set.new()))
          False -> None
        }),
      ),
      case open {
        True -> dom_utils.focus_and_select_element("role-name")
        False -> effect.none()
      },
    )
    Copy, Screen(page:, ..) -> #(
      model,
      effect.from(fn(dispatch) {
        copy_field("invite-link", page.link, fn(ok) { dispatch(Copied(ok)) })
      }),
    )
    Copied(ok), Screen(..) as screen -> #(
      Model(..model, screen: Screen(..screen, copied: Some(ok))),
      effect.none(),
    )
    _, _ -> #(model, effect.none())
  }
}

fn notice(problem: String, message: String) -> Element(msg) {
  case problem, message {
    "", "" -> element.none()
    "", message ->
      html.div([attr.attribute("role", "status"), attr.class("mb-6")], [
        ui.notice(message, ui.ColorGreen, False, None),
      ])
    problem, _ ->
      html.div([attr.attribute("role", "alert"), attr.class("mb-6")], [
        ui.notice(problem, ui.ColorRed, False, None),
      ])
  }
}

/// Keep personal data hidden if the signed-in subject changes or signs out.
pub fn view(model: Model, auth: session.Session) -> List(Element(Msg)) {
  case model.screen {
    Empty if auth == session.Pending || model.watching -> [
      ui.loading_state("Loading access", None, ui.ColorTeal),
    ]
    Empty | Denied -> [
      ui.error_state(
        ui.ErrorPermission,
        "Access unavailable",
        "Your account does not have permission to manage users and roles.",
        None,
      ),
    ]
    Invalid if model.tab == "join" -> [
      ui.error_state(
        ui.ErrorGeneric,
        "Account creation unavailable",
        "Reopen your invitation and try again.",
        None,
      ),
    ]
    Invalid -> [
      ui.error_state(
        ui.ErrorGeneric,
        "Unable to load this page",
        "Check your connection and try again.",
        Some(Retry),
      ),
    ]
    Invitation(fields) -> join("", "", fields)
    Screen(page:, query:, selected:, invite:, builder:, expanded:, copied:) ->
      case page.tab {
        "join" -> join(page.notice, page.problem, JoinDraft("", "", "", ""))
        _ ->
          case auth, session.subject(auth) == Some(page.subject) {
            session.Pending, _ -> [
              ui.loading_state("Loading access", None, ui.ColorTeal),
            ]
            _, False -> [
              ui.error_state(
                ui.ErrorPermission,
                "Sign in required",
                "Sign in and reopen Users & roles.",
                None,
              ),
            ]
            _, True -> [
              ui.page_header("Users & roles", None),
              tabs(page),
              notice(page.problem, page.notice),
              ..case page.tab {
                "people" -> people(page, query, selected)
                "invites" -> invitations(page, invite, copied)
                "roles" -> roles(page, builder, expanded)
                "actions" -> actions(page, query, expanded)
                _ -> []
              }
            ]
          }
      }
  }
}

fn tabs(page: Page) -> Element(msg) {
  let tab = fn(key, title, count) {
    let current = page.tab == key
    let color = case current {
      True -> ui.ColorPink
      False -> ui.ColorNeutral
    }
    ui.button_link(
      title <> " (" <> int.to_string(count) <> ")",
      routes.to_string(routes.Access(key)),
      color,
      current,
    )
  }
  html.nav(
    [
      attr.attribute("aria-label", "Access management"),
      attr.class("flex flex-wrap gap-3 mb-6"),
    ],
    [
      case page.can_manage {
        True -> tab("people", "People", page.people_count)
        False -> element.none()
      },
      case page.can_manage || page.can_invite {
        True -> tab("invites", "Invitations", page.invite_count)
        False -> element.none()
      },
      tab("roles", "Roles", page.role_count),
      tab("actions", "Actions", list.length(page.catalog)),
    ],
  )
}

fn form(
  page: Page,
  change: Change,
  children: List(Element(Msg)),
) -> Element(Msg) {
  ui.post_form(
    "/admin/users/data",
    metadata(page, change),
    Submit(change, page.revision),
    children,
  )
}

fn options(page: Page) -> List(#(String, String)) {
  list.map(page.available, fn(name) { #(name, name) })
}

fn people(
  page: Page,
  query: String,
  selected: Dict(String, String),
) -> List(Element(Msg)) {
  let term = string.lowercase(string.trim(query))
  let matches =
    list.filter(page.people, fn(p) {
      string.contains(string.lowercase(p.username <> " " <> p.email), term)
    })
  [
    ui.form_field(
      "Find people",
      "search",
      "search",
      "search",
      False,
      query,
      Some(Search),
      [attr.placeholder("Name or email")],
    ),
    ui.help_text(
      "Changing a role also affects permissions this person has granted to others.",
    ),
    case matches {
      [] ->
        ui.empty_state("No matching users", "Try another name or email.", None)
      _ ->
        element.keyed(
          html.div([], _),
          list.map(matches, fn(p) { #(p.id, person(page, p, selected)) }),
        )
    },
    ui.help_text(
      "Choose “No role” to remove privileged access while keeping sign-in enabled.",
    ),
  ]
}

fn person(page: Page, p: Person, selected: Dict(String, String)) -> Element(Msg) {
  let me = page.subject == p.id
  let name = case me {
    True -> p.username <> " (you)"
    False -> p.username
  }
  let role = case p.role {
    "" -> "No role"
    name -> name
  }
  let fixed =
    me || p.admin || { p.role != "" && !list.contains(page.available, p.role) }
  ui.card_with_title(p.id, name, [
    ui.help_text(p.email),
    html.div([attr.class("flex flex-wrap gap-2 mt-3")], [
      case p.admin {
        True -> ui.status_badge("Bootstrap admin", ui.ColorTeal)
        False -> element.none()
      },
      case p.inactive {
        True -> ui.status_badge("Inactive", ui.ColorOrange)
        False -> element.none()
      },
      case fixed {
        True -> ui.status_badge(role, ui.ColorPink)
        False -> element.none()
      },
    ]),
    case fixed {
      True -> element.none()
      False -> {
        let chosen = selected_role(selected, p.id, p.role)
        let state = case chosen == p.role && !p.inactive {
          True -> ui.ButtonStateDisabled
          False -> ui.ButtonStateNormal
        }
        form(page, Assign(p.id), [
          html.div([attr.class("sm:flex sm:items-center gap-4")], [
            html.div([attr.class("flex-1 min-w-0")], [
              ui.form_select(
                "Role for " <> p.username,
                "role-" <> p.id,
                "role",
                [#("", "No role"), ..options(page)],
                chosen,
                Select(p.id, _),
                [],
              ),
            ]),
            ui.submit("Save", ui.ColorTeal, state),
          ]),
        ])
      }
    },
  ])
}

fn email(value: String) -> Element(Msg) {
  ui.form_field(
    "Email address",
    "email",
    "email",
    "email",
    True,
    value,
    Some(Email),
    [
      attr.autocomplete("email"),
      attr.placeholder("name@example.com"),
      attr.attribute("maxlength", "254"),
    ],
  )
}

fn invitations(
  page: Page,
  invite: InviteDraft,
  copied: Option(Bool),
) -> List(Element(Msg)) {
  [
    case page.link {
      "" -> element.none()
      link ->
        ui.card_with_title("receipt", "Invitation link ready", [
          ui.form_field(
            "Invitation link",
            "invite-link",
            "link",
            "text",
            False,
            link,
            None,
            [],
          ),
          ui.content_container([
            ui.help_text(
              "Copy this link now. It works once for the invited email address and expires in 24 hours.",
            ),
            ui.button_on_click(
              "Copy link",
              ui.ColorTeal,
              ui.ButtonStateNormal,
              Copy,
            ),
            html.div([attr.attribute("role", "status")], [
              case copied {
                Some(True) -> ui.help_text("Copied.")
                Some(False) -> ui.help_text("Copy the selected link manually.")
                None -> element.none()
              },
            ]),
          ]),
        ])
    },
    case page.can_invite {
      True ->
        ui.card_with_title("invite", "Invite a new user", [
          form(page, IssueInvite, [
            html.div([attr.class("grid sm:grid-cols-2 gap-x-4")], [
              email(invite.email),
              ui.form_select(
                "Role",
                "invite-role",
                "role",
                case invite.role {
                  "" -> [#("", "Choose a role"), ..options(page)]
                  _ -> options(page)
                },
                invite.role,
                InviteRole,
                [attr.required(True)],
              ),
            ]),
            ui.content_container([
              ui.help_text("Share the link privately. No email will be sent."),
              ui.submit("Create link", ui.ColorTeal, case invite.role {
                "" -> ui.ButtonStateDisabled
                _ -> ui.ButtonStateNormal
              }),
            ]),
          ]),
        ])
      False -> element.none()
    },
    ui.card_with_title("pending", "Pending invitations", [
      case page.invites {
        [] -> ui.help_text("No pending invitations.")
        invites ->
          ui.content_container(
            list.map(invites, fn(i) {
              html.div(
                [
                  attr.class(
                    "flex flex-wrap gap-3 justify-between items-center",
                  ),
                ],
                [
                  html.div([attr.class("min-w-0")], [
                    ui.help_text(i.email),
                    ui.help_text("Expires " <> i.expires),
                  ]),
                  ui.status_badge(i.role, ui.ColorPink),
                  form(page, CancelInvite(i.id), [
                    ui.submit("Revoke link", ui.ColorRed, ui.ButtonStateNormal),
                  ]),
                ],
              )
            }),
          )
      },
    ]),
  ]
}

fn permission(key: String) -> String {
  case key {
    "articles.create" -> "Create articles"
    "articles.edit" -> "Edit articles"
    "articles.delete" -> "Delete articles"
    "articles.publish" -> "Publish and unpublish"
    "chat.close" -> "Close a chat"
    "chat.read" -> "Read chats"
    "chat.request" -> "Request a chat"
    "chat.respond" -> "Answer chat requests"
    "chat.send" -> "Send chat messages"
    "hnefatafl.create" -> "Create a Hnefatafl game"
    "hnefatafl.join" -> "Join a Hnefatafl game"
    "hnefatafl.live" -> "View a Hnefatafl board"
    "hnefatafl.move" -> "Make a Hnefatafl move"
    "hnefatafl.rematch" -> "Manage Hnefatafl rematches"
    "hnefatafl.watch" -> "Use a Hnefatafl spectator link"
    "phos.view" -> "View Phos traces"
    "profile.edit" -> "Edit your profile"
    "profile.password" -> "Change your password"
    "profile.read" -> "View your profile"
    "roles.manage" -> "Manage role templates"
    "urls.create" -> "Create your own short links"
    "urls.delete" -> "Delete your short links"
    "urls.edit" -> "Edit your short links"
    "users.invite" -> "Invite people"
    "users.manage" -> "View users and assign roles"
    _ -> key
  }
}

fn scope(key: String) -> String {
  case key {
    "articles.create" -> "Start an unpublished article."
    "articles.edit" ->
      "Edit drafts. Editing a published article also requires articles.publish."
    "articles.publish" ->
      "Publish or unpublish an article. Changing the text also requires articles.edit."
    "articles.delete" -> "Delete a draft or a published article."
    "chat.close" -> "End a conversation you belong to."
    "chat.read" -> "Read your conversations and their live updates."
    "chat.request" -> "Open a private chat request."
    "chat.respond" -> "See open requests and join one as the responder."
    "chat.send" -> "Send messages and typing indicators in your open chats."
    "hnefatafl.create" ->
      "Start a private game and choose a side. Viewing the board also requires hnefatafl.live."
    "hnefatafl.join" -> "Take an open seat with a valid player invitation."
    "hnefatafl.live" ->
      "Follow a game or replay as a player or invited spectator. Players can acknowledge moves."
    "hnefatafl.move" -> "Play a legal move on your turn from your own seat."
    "hnefatafl.rematch" ->
      "Offer, accept or decline a rematch as a player in a finished game."
    "hnefatafl.watch" ->
      "Redeem a spectator invitation. Viewing the board also requires hnefatafl.live."
    "phos.view" -> "Open the Phos dashboard and follow live traces in Debug."
    "profile.edit" -> "Change your username or email. With profile read access, manage notification topics and send tests."
    "profile.password" ->
      "Change your own password using your current password."
    "profile.read" -> "Read your account details. Notification settings also require profile edit access."
    "roles.manage" ->
      "Create role templates and remove unused custom roles within your delegation rights."
    "urls.create" -> "Create a short link owned by your account."
    "urls.delete" -> "Remove a short link owned by your account."
    "urls.edit" ->
      "Change, activate or deactivate a short link owned by your account."
    "users.invite" ->
      "Invite someone to a role you can grant and revoke your own invitations."
    "users.manage" ->
      "View people and their access, assign or remove roles, and revoke invitations. You cannot change your own role or the bootstrap admin."
    _ -> ""
  }
}

fn allowed_cell(allowed: Bool) -> Element(msg) {
  case allowed {
    True -> ui.status_badge("Yes", ui.ColorTeal)
    False -> html.text("—")
  }
}

fn actions(
  page: Page,
  query: String,
  expanded: Set(Panel),
) -> List(Element(Msg)) {
  let term = string.lowercase(string.trim(query))
  let matches =
    list.filter(page.catalog, fn(key) {
      string.contains(string.lowercase(key <> " " <> permission(key)), term)
    })
  [
    ui.form_field(
      "Find an action",
      "action-search",
      "search",
      "search",
      False,
      query,
      Some(Search),
      [attr.placeholder("Name or permission key")],
    ),
    ui.help_text(
      "Act lets you use an action. Delegate lets you pass it on through roles or invitations. Role templates show what a role grants.",
    ),
    ..case matches {
      [] -> [
        ui.empty_state(
          "No matching actions",
          "Try another name or permission key.",
          None,
        ),
      ]
      _ -> list.map(matches, fn(key) { action_card(page, key, expanded) })
    }
  ]
}

fn action_card(page: Page, key: String, expanded: Set(Panel)) -> Element(Msg) {
  let row = fn(name, act, delegations) {
    #(
      name,
      allowed_cell(list.contains(act, key)),
      allowed_cell(list.contains(delegations, key)),
    )
  }
  let includes = fn(act, delegations) {
    list.contains(act, key) || list.contains(delegations, key)
  }
  let people =
    page.holders
    |> list.filter(fn(h) { h.name == "" || includes(h.act, h.delegations) })
    |> list.map(fn(h) {
      let label = case h.name {
        "" -> "You"
        "Guest game sessions" -> h.name
        name -> "@" <> name
      }
      row(label, h.act, h.delegations)
    })
  let templates =
    page.roles
    |> list.filter(fn(r) { includes(r.act, r.delegations) })
    |> list.map(fn(r) { row(r.name, r.act, r.delegations) })
  ui.card_with_title(key, permission(key), [
    ui.status_badge(key, ui.ColorNeutral),
    html.div([attr.class("mt-3")], [ui.help_text(scope(key))]),
    ui.choice_table(#("Person", "Act", "Delegate"), people),
    ui.disclosure(
      "Role templates",
      ui.WithBadge(ui.status_badge(
        int.to_string(list.length(templates)),
        ui.ColorNeutral,
      )),
      set.contains(expanded, ActionPanel(key)),
      TogglePanel(ActionPanel(key)),
      case templates {
        [] -> [ui.help_text("No role grants this action.")]
        _ -> [ui.choice_table(#("Role", "Act", "Delegate"), templates)]
      },
    ),
  ])
}

type Permissions {
  Template(Role)
  Draft(RoleDraft)
}

fn permissions(page: Page, role: Permissions) -> Element(Msg) {
  let rows =
    list.map(page.catalog, fn(key) {
      let name = permission(key)
      let cell = fn(action, field) {
        case role {
          Draft(draft) ->
            ui.checkbox(
              action <> " · " <> name,
              field,
              key,
              list.contains(page.delegations, key),
              set.contains(draft.checks, #(field, key)),
              Choose(field, key, _),
            )
          Template(r) -> {
            let allowed = case field {
              "act" -> r.act
              _ -> r.delegations
            }
            allowed_cell(list.contains(allowed, key))
          }
        }
      }
      #(name, cell("Act", "act"), cell("Delegate", "delegate"))
    })
  ui.choice_table(#("Permission", "Act", "Delegate"), rows)
}

fn roles(
  page: Page,
  builder: Option(RoleDraft),
  expanded: Set(Panel),
) -> List(Element(Msg)) {
  [
    ui.content_container([
      ui.help_text(
        "Act lets a person use a permission. Delegate lets them pass it on when assigning roles or inviting people.",
      ),
      case page.can_define, builder {
        False, _ -> element.none()
        True, None ->
          ui.button_on_click(
            "New role",
            ui.ColorTeal,
            ui.ButtonStateNormal,
            Build(True),
          )
        True, Some(draft) ->
          ui.card_with_title("builder", "New role", [
            form(page, SaveRole, [
              ui.form_field(
                "Role name",
                "role-name",
                "role",
                "text",
                True,
                draft.name,
                Some(RoleName),
                [
                  attr.placeholder("e.g. Publisher"),
                  attr.attribute("maxlength", "40"),
                  attr.pattern("[A-Za-z][A-Za-z0-9 _\\-]{0,39}"),
                ],
              ),
              permissions(page, Draft(draft)),
              html.div([attr.class("flex flex-wrap gap-3 mt-4")], [
                ui.submit("Save role", ui.ColorTeal, ui.ButtonStateNormal),
                ui.button_on_click(
                  "Cancel",
                  ui.ColorNeutral,
                  ui.ButtonStateNormal,
                  Build(False),
                ),
              ]),
            ]),
          ])
      },
    ]),
    ..list.map(page.roles, fn(role) {
      let counts =
        int.to_string(list.length(role.act))
        <> " act · "
        <> int.to_string(list.length(role.delegations))
        <> " delegate"
      ui.card("role", [
        ui.disclosure(
          role.name,
          ui.WithBadge(ui.status_badge(counts, ui.ColorNeutral)),
          set.contains(expanded, RolePanel(role.name)),
          TogglePanel(RolePanel(role.name)),
          [
            permissions(page, Template(role)),
            case
              page.can_define
              && role.custom
              && list.contains(page.available, role.name)
            {
              True ->
                form(page, RemoveRole(role.name), [
                  ui.content_container([
                    ui.help_text("Only unused roles can be removed."),
                    ui.submit("Remove role", ui.ColorRed, ui.ButtonStateNormal),
                  ]),
                ])
              False -> element.none()
            },
          ],
        ),
      ])
    })
  ]
}

fn join(
  message: String,
  problem: String,
  fields: JoinDraft,
) -> List(Element(Msg)) {
  case message, problem, fields.token {
    "", "", "" -> [
      ui.page_header("Join jst.dev", None),
      ui.notice(
        "Open the full invitation link to create an account.",
        ui.ColorOrange,
        False,
        None,
      ),
    ]
    "", "", _ -> [
      ui.page_header(
        "Join jst.dev",
        Some("Use the email address that was invited."),
      ),
      ui.card("join", [
        ui.post_form("/join/accept", [#("token", fields.token)], Accept, [
          email(fields.email),
          ui.form_field(
            "Username",
            "username",
            "username",
            "text",
            True,
            fields.username,
            Some(Username),
            [
              attr.autocomplete("username"),
              attr.pattern("[A-Za-z0-9][A-Za-z0-9._\\-]{1,39}"),
              attr.attribute("maxlength", "40"),
            ],
          ),
          ui.form_field(
            "Password",
            "password",
            "password",
            "password",
            True,
            fields.password,
            Some(Password),
            [
              attr.autocomplete("new-password"),
              attr.attribute("minlength", "12"),
              attr.attribute("maxlength", "256"),
            ],
          ),
          ui.content_container([
            ui.help_text("Use at least 12 characters."),
            ui.submit("Create account", ui.ColorTeal, ui.ButtonStateNormal),
          ]),
        ]),
      ]),
    ]
    _, _, _ -> [
      ui.page_header(
        case message {
          "" -> "Join jst.dev"
          _ -> "Welcome"
        },
        None,
      ),
      ui.content_container([
        notice(problem, message),
        ui.button_link("Go to jst.dev", "/", ui.ColorTeal, False),
      ]),
    ]
  }
}
