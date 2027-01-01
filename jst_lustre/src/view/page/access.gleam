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
import utils/password
import utils/user
import view/profile_fields
import view/ui

type Person {
  Person(
    id: String,
    fields: user.Fields,
    invitation_id: String,
    role: String,
    admin: Bool,
    inactive: Bool,
    individual: Bool,
  )
}

type Invite {
  Invite(
    id: String,
    invitation_id: String,
    email: String,
    role: String,
    expires: String,
  )
}

type Choice {
  Choice(
    label: String,
    action: String,
    user: String,
    admin: String,
    delegated_scope: String,
  )
}

type Service {
  Service(name: String, note: String, choices: List(Choice))
}

type Role {
  Role(
    name: String,
    act: List(String),
    delegations: List(String),
    wide: List(String),
    custom: Bool,
  )
}

type Holder {
  Holder(
    name: String,
    act: List(String),
    delegations: List(String),
    wide: List(String),
  )
}

type Page {
  Page(
    tab: String,
    subject: String,
    revision: String,
    problem: String,
    retry_join: Bool,
    notice: String,
    link: String,
    issued_invitation_id: String,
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
    services: List(Service),
    can_assign: Bool,
    can_revoke: Bool,
    can_delete: Bool,
    can_read_roles: Bool,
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
  JoinDraft(
    token: String,
    profile: user.Fields,
    password: String,
    problem: String,
  )
}

type InviteDraft {
  InviteDraft(invitation_id: String, role: String)
}

type RoleDraft {
  RoleDraft(name: String, checks: Set(#(String, String)), preview: String)
}

/// Identify panels by resource, independent of filtering and list order.
pub type Panel {
  RolePanel(String)
  ActionPanel(String)
  ServicePanel(String)
  DelegationPanel
  ReviewPanel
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
  JoinField(user.Edit)
  Password(String)
  InvitationId(String)
  InviteRole(String)
  TogglePanel(Panel)
  Build(Bool)
  RoleName(String)
  Choose(String, String, Bool)
  Preset(String, Bool, Bool)
  ResetDefaults
  Preview(String)
  ExpandAll(Bool)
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
      screen: Invitation(JoinDraft(token, user.empty_fields, "", "")),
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
      let role = case list.contains(page.available, "User") {
        True -> "User"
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
    _ if page.can_revoke || page.can_invite -> "invites"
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
          let page =
            Page(
              ..page,
              tab: next,
              problem: "",
              notice: "",
              link: "",
              issued_invitation_id: "",
            )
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
  session.permission_any(auth, [
    "user.read", "user.assign", "invitation.create", "invitation.revoke",
    "role.read", "role.create", "role.delete",
  ])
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
            Ok(person) if person.admin -> None
            Ok(person) -> {
              let choice = selected_role(selected, id, person.role)
              case
                choice == "_individual"
                || { person.individual && !dict.has_key(selected, id) }
              {
                True -> None
                False -> Some([#("role", choice), ..fixed])
              }
            }
            Error(_) -> None
          }
        IssueInvite -> {
          let id = string.trim(invite.invitation_id)
          case id != "" && list.contains(page.available, invite.role) {
            True ->
              Some([#("invitation_id", id), #("role", invite.role), ..fixed])
            False -> None
          }
        }
        SaveRole ->
          case builder {
            Some(draft) ->
              Some([
                #("role", draft.name),
                ..list.append(set.to_list(normalized(draft.checks)), fixed)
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
    Screen(page:, ..) if page.tab == "join" && model.tab == "join" -> {
      let screen = case model.screen {
        Invitation(fields) if page.retry_join && page.problem != "" ->
          Invitation(JoinDraft(..fields, password: "", problem: page.problem))
        _ -> response.screen
      }
      Model(..model, screen:)
    }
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
            issued_invitation_id: old.issued_invitation_id,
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
            ServicePanel(name) ->
              list.any(page.services, fn(s) { s.name == name })
            DelegationPanel | ReviewPanel -> fresh.can_define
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
  use first_name <- decode.optional_field("FirstName", "", decode.string)
  use last_name <- decode.optional_field("LastName", "", decode.string)
  use birthday <- decode.optional_field("Birthday", "", decode.string)
  use invitation_id <- decode.optional_field("InvitationID", "", decode.string)
  use role <- decode.field("Role", decode.string)
  use admin <- decode.field("Admin", decode.bool)
  use inactive <- decode.field("Inactive", decode.bool)
  use individual <- decode.optional_field("Individual", False, decode.bool)
  decode.success(Person(
    id,
    user.Fields(username, email, first_name, last_name, birthday),
    invitation_id,
    role,
    admin,
    inactive,
    individual,
  ))
}

fn invite_decoder() -> Decoder(Invite) {
  use id <- decode.field("ID", decode.string)
  use invitation_id <- decode.optional_field("InvitationID", "", decode.string)
  use email <- decode.field("Email", decode.string)
  use role <- decode.field("Role", decode.string)
  use expires <- decode.field("Expires", decode.string)
  decode.success(Invite(id, invitation_id, email, role, expires))
}

fn role_decoder() -> Decoder(Role) {
  use name <- decode.field("Name", decode.string)
  use act <- decode.field("Act", rows(decode.string))
  use delegations <- decode.field("Delegate", rows(decode.string))
  use wide <- decode.optional_field("Wide", [], rows(decode.string))
  use custom <- decode.field("Custom", decode.bool)
  decode.success(Role(name, act, delegations, wide, custom))
}

fn holder_decoder() -> Decoder(Holder) {
  use name <- decode.field("Name", decode.string)
  use act <- decode.field("Act", rows(decode.string))
  use delegations <- decode.field("Delegate", rows(decode.string))
  use wide <- decode.optional_field("Wide", [], rows(decode.string))
  decode.success(Holder(name, act, delegations, wide))
}

fn choice_decoder() -> Decoder(Choice) {
  use label <- decode.field("Label", decode.string)
  use action <- decode.field("Action", decode.string)
  use user <- decode.field("User", decode.string)
  use admin <- decode.field("Admin", decode.string)
  use delegated_scope <- decode.field("Delegate", decode.string)
  decode.success(Choice(label, action, user, admin, delegated_scope))
}

fn service_decoder() -> Decoder(Service) {
  use name <- decode.field("Name", decode.string)
  use note <- decode.field("Note", decode.string)
  use choices <- decode.field("Choices", decode.list(choice_decoder()))
  decode.success(Service(name, note, choices))
}

fn page_decoder() -> Decoder(Page) {
  use tab <- decode.field("Tab", decode.string)
  use subject <- decode.field("Subject", decode.string)
  use revision <- decode.field("Revision", decode.string)
  use problem <- decode.field("Problem", decode.string)
  use retry_join <- decode.optional_field("RetryJoin", False, decode.bool)
  use notice <- decode.field("Notice", decode.string)
  use link <- decode.field("Link", decode.string)
  use issued_invitation_id <- decode.optional_field(
    "IssuedInvitationID",
    "",
    decode.string,
  )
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
  use services <- decode.optional_field("Services", [], rows(service_decoder()))
  use assign <- decode.optional_field("CanAssign", False, decode.bool)
  use revoke <- decode.optional_field("CanRevoke", False, decode.bool)
  use delete <- decode.optional_field("CanDelete", False, decode.bool)
  use read_roles <- decode.optional_field("CanReadRoles", False, decode.bool)
  decode.success(Page(
    tab,
    subject,
    revision,
    problem,
    retry_join,
    notice,
    link,
    issued_invitation_id,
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
    services,
    assign,
    revoke,
    delete,
    read_roles,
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
        Error(http.OtherError(status, data))
          if model.tab == "join" && { status == 403 || status == 503 }
        -> receive(model, subject, data, None)
        Error(http.OtherError(400, data)) | Error(http.OtherError(409, data)) ->
          receive(model, subject, data, None)
        Error(http.Unauthorized) | Error(http.OtherError(403, _)) ->
          Model(..clear(model), tab: model.tab, screen: Denied)
        Error(_) -> Model(..clear(model), tab: model.tab, screen: Invalid)
      }
      #(next, effect.none())
    }
    Accept, Invitation(fields) ->
      case join_button_state(fields, model.pending) {
        ui.ButtonStateNormal ->
          submit(model, "", None, [
            #("token", fields.token),
            #("username", fields.profile.username),
            #("email", fields.profile.email),
            #("first_name", fields.profile.first_name),
            #("last_name", fields.profile.last_name),
            #("birthday", fields.profile.birthday),
            #("password", fields.password),
          ])
        _ -> #(model, effect.none())
      }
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
    JoinField(change), Invitation(fields) -> {
      let profile = user.edit(fields.profile, change)
      #(
        Model(..model, screen: Invitation(JoinDraft(..fields, profile:))),
        effect.none(),
      )
    }
    Password(password), Invitation(fields) -> #(
      Model(..model, screen: Invitation(JoinDraft(..fields, password:))),
      effect.none(),
    )
    InvitationId(invitation_id), Screen(invite:, ..) as screen -> #(
      Model(
        ..model,
        screen: Screen(..screen, invite: InviteDraft(..invite, invitation_id:)),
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
    Preview(subject), Screen(builder: Some(draft), ..) as screen -> #(
      Model(
        ..model,
        screen: Screen(
          ..screen,
          builder: Some(RoleDraft(..draft, preview: subject)),
        ),
      ),
      effect.none(),
    )
    ExpandAll(open), Screen(page:, expanded:, ..) as screen -> {
      let panels =
        list.fold(page.services, expanded, fn(acc, service) {
          membership(acc, ServicePanel(service.name), open)
        })
      #(
        Model(..model, screen: Screen(..screen, expanded: panels)),
        effect.none(),
      )
    }
    ResetDefaults, Screen(page:, builder: Some(draft), ..) as screen -> #(
      Model(
        ..model,
        screen: Screen(
          ..screen,
          builder: Some(RoleDraft(..draft, checks: defaults(page))),
        ),
      ),
      effect.none(),
    )
    Preset(name, admin, on), Screen(page:, builder: Some(draft), ..) as screen -> {
      let checks = case list.find(page.services, fn(s) { s.name == name }) {
        Error(_) -> draft.checks
        Ok(service) ->
          list.fold(service.choices, draft.checks, fn(acc, c) {
            case list.contains(page.delegations, c.action) {
              False -> acc
              True -> {
                let next = case admin && c.admin != "" {
                  True -> membership(acc, #(admin_field(c), c.action), on)
                  False -> acc
                }
                case
                  c.user != ""
                  && {
                    { admin && on }
                    || { !admin && !set.contains(acc, #("wide", c.action)) }
                  }
                {
                  True -> membership(next, #("act", c.action), on)
                  False -> next
                }
              }
            }
          })
      }
      #(
        Model(
          ..model,
          screen: Screen(..screen, builder: Some(RoleDraft(..draft, checks:))),
        ),
        effect.none(),
      )
    }
    Build(open), Screen(page:, ..) as screen -> #(
      Model(
        ..model,
        screen: Screen(..screen, builder: case open {
          True -> Some(RoleDraft("", defaults(page), "{subject}"))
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
    Invitation(fields) -> join("", "", fields, model.pending)
    Screen(page:, query:, selected:, invite:, builder:, expanded:, copied:) ->
      case page.tab {
        "join" ->
          join(
            page.notice,
            page.problem,
            JoinDraft("", user.empty_fields, "", ""),
            False,
          )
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
    let current = page.tab == routes.access_key(key)
    let color = case current {
      True -> ui.ColorPink
      False -> ui.ColorNeutral
    }
    ui.button_link(
      title <> " (" <> int.to_string(count) <> ")",
      routes.Access(key),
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
        True -> tab(routes.People, "People", page.people_count)
        False -> element.none()
      },
      case page.can_revoke || page.can_invite {
        True -> tab(routes.Invites, "Invitations", page.invite_count)
        False -> element.none()
      },
      tab(routes.Roles, "Roles", page.role_count),
      tab(routes.Actions, "Actions", list.length(page.catalog)),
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
      let fields = p.fields
      [
        fields.username,
        fields.first_name <> " " <> fields.last_name,
        fields.email,
        p.invitation_id,
      ]
      |> list.any(fn(value) { string.contains(string.lowercase(value), term) })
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
      [attr.placeholder("Name, email or invitation ID")],
    ),
    ui.help_text(
      "Changing a role also affects permissions this person has granted to others.",
    ),
    case matches {
      [] ->
        ui.empty_state(
          "No matching users",
          "Try another name, email or invitation ID.",
          None,
        )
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
    True -> p.fields.username <> " (you)"
    False -> p.fields.username
  }
  let role = case p.individual, p.role {
    True, _ -> "Individual grants"
    _, "" -> "No role"
    _, name -> name
  }
  let fixed =
    !page.can_assign
    || me
    || p.admin
    || { p.role != "" && !list.contains(page.available, p.role) }
  ui.card_with_title(p.id, name, [
    invitation_label(p.invitation_id),
    element.fragment(profile_fields.summary(p.fields)),
    ui.help_text("Account ID · " <> p.id),
    html.div([attr.class("flex flex-wrap gap-2 mt-3")], [
      case p.admin {
        True -> ui.status_badge("Bootstrap operator", ui.ColorTeal)
        False -> element.none()
      },
      case p.inactive {
        True -> ui.status_badge("Inactive", ui.ColorOrange)
        False -> element.none()
      },
      case fixed && !p.admin {
        True -> ui.status_badge(role, ui.ColorPink)
        False -> element.none()
      },
    ]),
    case fixed {
      True -> element.none()
      False -> {
        let choices = [#("", "No role"), ..options(page)]
        let #(current, choices) = case p.individual {
          True -> #("_individual", [
            #("_individual", "Keep individual grants"),
            ..choices
          ])
          False -> #(p.role, choices)
        }
        let chosen = selected_role(selected, p.id, current)
        let state = case
          chosen == "_individual" || { chosen == current && !p.inactive }
        {
          True -> ui.ButtonStateDisabled
          False -> ui.ButtonStateNormal
        }
        form(page, Assign(p.id), [
          html.div([attr.class("sm:flex sm:items-center gap-4")], [
            html.div([attr.class("flex-1 min-w-0")], [
              ui.form_select(
                "Role for " <> p.fields.username,
                "role-" <> p.id,
                "role",
                choices,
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

fn invitation_label(id: String) -> Element(msg) {
  case id {
    "" -> element.none()
    _ -> ui.help_text("Invitation ID · " <> id)
  }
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
          invitation_label(page.issued_invitation_id),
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
              "Copy this link now and send it privately. Anyone with the link can use it once within 24 hours.",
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
              ui.form_field(
                "Invitation ID",
                "invitation-id",
                "invitation_id",
                "text",
                True,
                invite.invitation_id,
                Some(InvitationId),
                [
                  attr.autocomplete("off"),
                  attr.placeholder("member-042"),
                  attr.attribute("maxlength", "64"),
                ],
              ),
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
              case invite.role {
                "User" ->
                  ui.help_text(
                    "The User role includes all available Use permissions. Manage and Delegate are off.",
                  )
                _ -> element.none()
              },
              ui.help_text(
                "Use a unique, private ID to find this member in People even if they change their username or profile. Email is optional. No email will be sent.",
              ),
              ui.submit(
                "Create link",
                ui.ColorTeal,
                case
                  invite.role == "" || string.trim(invite.invitation_id) == ""
                {
                  True -> ui.ButtonStateDisabled
                  False -> ui.ButtonStateNormal
                },
              ),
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
                    case i.invitation_id {
                      "" -> ui.help_text(i.email)
                      id -> invitation_label(id)
                    },
                    ui.help_text("Expires " <> i.expires),
                  ]),
                  ui.status_badge(
                    case i.role {
                      "" -> "Individual grants"
                      name -> name
                    },
                    ui.ColorPink,
                  ),
                  case page.can_revoke {
                    False -> element.none()
                    True ->
                      form(page, CancelInvite(i.id), [
                        ui.submit(
                          "Revoke link",
                          ui.ColorRed,
                          ui.ButtonStateNormal,
                        ),
                      ])
                  },
                ],
              )
            }),
          )
      },
    ]),
  ]
}

fn choices(page: Page) -> List(Choice) {
  list.flat_map(page.services, fn(s) { s.choices })
}

fn choice(page: Page, key: String) -> Choice {
  list.find(choices(page), fn(c) { c.action == key })
  |> result.unwrap(Choice(key, key, "", "", ""))
}

fn admin_field(c: Choice) -> String {
  case c.user {
    "" -> "act"
    _ -> "wide"
  }
}

fn normalized(checks: Set(#(String, String))) -> Set(#(String, String)) {
  set.fold(checks, checks, fn(acc, pair) {
    case pair {
      #("wide", key) -> set.insert(acc, #("act", key))
      _ -> acc
    }
  })
}

fn defaults(page: Page) -> Set(#(String, String)) {
  choices(page)
  |> list.filter(fn(c) {
    c.user != "" && list.contains(page.delegations, c.action)
  })
  |> list.map(fn(c) { #("act", c.action) })
  |> set.from_list
}

fn access_label(c: Choice, wide: Bool) -> String {
  case c.user, c.admin, wide {
    "", "", _ -> ""
    "", scope, _ | _, scope, True -> "Manage · " <> scope
    scope, _, False -> "Use · " <> scope
  }
}

fn action_count(keys: List(String)) -> String {
  case list.length(keys) {
    1 -> "1 action"
    n -> int.to_string(n) <> " actions"
  }
}

fn scope_text(scope: String) -> Element(msg) {
  case scope {
    "" -> element.none()
    _ -> ui.help_text(scope)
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
      string.contains(
        string.lowercase(key <> " " <> choice(page, key).label),
        term,
      )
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
      "Use and Manage show who can perform each action and where. Delegate shows who can pass it on through roles or invitations.",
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
  let c = choice(page, key)
  let row = fn(name, act, delegations, wide) {
    #(
      name,
      case list.contains(act, key) {
        False -> allowed_cell(False)
        True -> scope_text(access_label(c, list.contains(wide, key)))
      },
      case list.contains(delegations, key) {
        False -> allowed_cell(False)
        True -> scope_text(c.delegated_scope)
      },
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
        "Guest game sessions" | "Guest chat sessions" -> h.name
        name -> "@" <> name
      }
      row(label, h.act, h.delegations, h.wide)
    })
  let templates =
    page.roles
    |> list.filter(fn(r) { includes(r.act, r.delegations) })
    |> list.map(fn(r) { row(r.name, r.act, r.delegations, r.wide) })
  ui.card_with_title(key, choice(page, key).label, [
    ui.status_badge(key, ui.ColorNeutral),
    html.div([attr.class("mt-3")], [
      case c.user {
        "" -> element.none()
        path -> ui.help_text("Use · " <> path)
      },
      case c.admin {
        "" -> element.none()
        path -> ui.help_text("Manage · " <> path)
      },
      case c.delegated_scope {
        "" -> element.none()
        path -> ui.help_text("Delegate · " <> path)
      },
    ]),
    ui.choice_table(#("Person", "Access", "Delegate"), people),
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
        _ -> [ui.choice_table(#("Role", "Access", "Delegate"), templates)]
      },
    ),
  ])
}

fn review(
  page: Page,
  act: List(String),
  wide: List(String),
  delegated_scope: List(String),
  subject: String,
) -> Element(Msg) {
  let rows =
    choices(page)
    |> list.filter(fn(c) {
      list.contains(act, c.action) || list.contains(delegated_scope, c.action)
    })
    |> list.map(fn(c) {
      let scope =
        access_label(c, list.contains(wide, c.action))
        |> string.replace("{subject}", subject)
      let cell = fn(items, value) {
        case list.contains(items, c.action) {
          True -> scope_text(value)
          False -> allowed_cell(False)
        }
      }
      #(c.action, cell(act, scope), cell(delegated_scope, c.delegated_scope))
    })
  ui.choice_table(#("Action", "Access", "Delegate"), rows)
}

fn preset_box(
  page: Page,
  draft: RoleDraft,
  s: Service,
  admin: Bool,
) -> Element(Msg) {
  let flag = case admin {
    True -> "Manage"
    False -> "Use"
  }
  let entries =
    list.filter(s.choices, fn(c) {
      case admin {
        True -> c.admin != ""
        False -> c.user != ""
      }
    })
  let selected = normalized(draft.checks)
  let on = fn(c) {
    set.contains(selected, #(
      case admin {
        True -> admin_field(c)
        False -> "act"
      },
      c.action,
    ))
  }
  let count = list.length(list.filter(entries, on))
  let total = list.length(entries)
  let complete =
    count == total
    && total > 0
    && {
      !admin
      || list.all(s.choices, fn(c) {
        c.user == "" || set.contains(selected, #("act", c.action))
      })
    }
  let enabled =
    total > 0
    && list.all(s.choices, fn(c) {
      { !admin && c.user == "" } || list.contains(page.delegations, c.action)
    })
    && {
      admin
      || list.any(entries, fn(c) {
        !set.contains(selected, #("wide", c.action))
      })
    }
  ui.scoped_checkbox(
    s.name <> " " <> flag,
    "preset",
    s.name,
    enabled,
    complete,
    count > 0 && !complete,
    case total {
      0 -> "N/A"
      _ -> int.to_string(count) <> "/" <> int.to_string(total)
    },
    Preset(s.name, admin, _),
  )
}

fn action_box(
  page: Page,
  draft: RoleDraft,
  c: Choice,
  field: String,
  scope: String,
  title: String,
) -> Element(Msg) {
  use <- bool.guard(scope == "", allowed_cell(False))
  let included =
    field == "act" && set.contains(draft.checks, #("wide", c.action))
  let shown = string.replace(scope, "{subject}", draft.preview)
  let enabled = list.contains(page.delegations, c.action) && !included
  ui.scoped_checkbox(
    title <> " · " <> c.action <> " · " <> shown,
    field,
    c.action,
    enabled,
    included || set.contains(draft.checks, #(field, c.action)),
    False,
    shown,
    Choose(field, c.action, _),
  )
}

fn editor(page: Page, draft: RoleDraft, expanded: Set(Panel)) -> Element(Msg) {
  let all =
    list.all(page.services, fn(s) {
      set.contains(expanded, ServicePanel(s.name))
    })
  let items = set.to_list(normalized(draft.checks))
  let keys = fn(field) {
    items
    |> list.filter(fn(pair) { pair.0 == field })
    |> list.map(fn(pair) { pair.1 })
  }
  let groups =
    list.map(page.services, fn(s) {
      let panel = ServicePanel(s.name)
      let rows =
        list.map(s.choices, fn(c) {
          ui.scope_row(
            c.label,
            c.action,
            action_box(page, draft, c, "act", c.user, "Use"),
            action_box(page, draft, c, admin_field(c), c.admin, "Manage"),
          )
        })
      ui.scope_group(
        s.name,
        set.contains(expanded, panel),
        TogglePanel(panel),
        preset_box(page, draft, s, False),
        preset_box(page, draft, s, True),
        list.append(rows, [ui.help_text(s.note)]),
      )
    })
  let delegates =
    list.map(choices(page), fn(c) {
      ui.scope_row(
        c.label,
        c.action,
        element.none(),
        action_box(page, draft, c, "delegate", c.delegated_scope, "Delegate"),
      )
    })
  ui.content_container([
    ui.form_select(
      "Subject preview",
      "subject-preview",
      "preview",
      [
        #("{subject}", "Template · {subject}"),
        #(page.subject, "Preview with my ID"),
      ],
      draft.preview,
      Preview,
      [],
    ),
    html.div([attr.class("flex flex-wrap gap-3")], [
      ui.button_on_click(
        case all {
          True -> "Collapse all"
          False -> "Expand all"
        },
        ui.ColorNeutral,
        ui.ButtonStateNormal,
        ExpandAll(!all),
      ),
      ui.button_on_click(
        "Restore User defaults",
        ui.ColorNeutral,
        ui.ButtonStateNormal,
        ResetDefaults,
      ),
    ]),
    ui.help_text(
      "Expand a service to choose individual actions. Selecting Manage for a service includes Use. A scope ending in .* includes all descendants.",
    ),
    ui.help_text("You can select only rights you can delegate."),
    html.div([], [ui.scope_heading(), ..groups]),
    ui.disclosure(
      "Advanced · Delegate",
      ui.WithBadge(ui.status_badge(
        int.to_string(list.length(keys("delegate"))),
        ui.ColorNeutral,
      )),
      set.contains(expanded, DelegationPanel),
      TogglePanel(DelegationPanel),
      [
        ui.help_text(
          "Delegate lets this role pass on selected permissions, including the right to delegate them again. Use and Manage remain separate.",
        ),
        ..delegates
      ],
    ),
    ui.disclosure(
      "Review Scion grants",
      ui.WithBadge(ui.status_badge(action_count(keys("act")), ui.ColorTeal)),
      set.contains(expanded, ReviewPanel),
      TogglePanel(ReviewPanel),
      [review(page, keys("act"), keys("wide"), keys("delegate"), draft.preview)],
    ),
  ])
}

fn roles(
  page: Page,
  builder: Option(RoleDraft),
  expanded: Set(Panel),
) -> List(Element(Msg)) {
  [
    ui.content_container([
      ui.help_text(
        "Use covers everyday actions. Manage can extend an action to other people’s data. For example, it can let you disable anyone’s short links. Delegate lets people pass permissions on to others and is off by default.",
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
              editor(page, draft, expanded),
              html.div([attr.class("flex flex-wrap gap-3 mt-4")], [
                ui.submit(
                  "Save role",
                  ui.ColorTeal,
                  case set.size(draft.checks) {
                    0 -> ui.ButtonStateDisabled
                    _ -> ui.ButtonStateNormal
                  },
                ),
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
    ..list.map(
      case page.can_read_roles {
        True -> page.roles
        False -> []
      },
      fn(role) {
        let counts =
          action_count(role.act)
          <> " · "
          <> int.to_string(list.length(role.delegations))
          <> " delegated"
        ui.card("role", [
          ui.disclosure(
            role.name,
            ui.WithBadge(ui.status_badge(counts, ui.ColorNeutral)),
            set.contains(expanded, RolePanel(role.name)),
            TogglePanel(RolePanel(role.name)),
            [
              review(page, role.act, role.wide, role.delegations, "{subject}"),
              case
                page.can_delete
                && role.custom
                && list.contains(page.available, role.name)
              {
                True ->
                  form(page, RemoveRole(role.name), [
                    ui.content_container([
                      ui.help_text("Only unused roles can be removed."),
                      ui.submit(
                        "Remove role",
                        ui.ColorRed,
                        ui.ButtonStateNormal,
                      ),
                    ]),
                  ])
                False -> element.none()
              },
            ],
          ),
        ])
      },
    )
  ]
}

fn join_button_state(fields: JoinDraft, pending: Bool) -> ui.ButtonState {
  let valid =
    fields.token != ""
    && string.trim(fields.profile.username) != ""
    && password.problem(fields.password) == None
  case pending, valid {
    True, _ -> ui.ButtonStatePending
    False, False -> ui.ButtonStateDisabled
    False, True -> ui.ButtonStateNormal
  }
}

fn join(
  message: String,
  problem: String,
  fields: JoinDraft,
  pending: Bool,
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
        Some(
          "Choose a username and password. You can leave the other fields blank.",
        ),
      ),
      ui.card("join", [
        ui.post_form("/join/accept", [#("token", fields.token)], Accept, [
          profile_fields.username(fields.profile.username, True, JoinField),
          ui.help_text(
            "Use 2–40 letters (A–Z), digits, dots, hyphens or underscores. Start with a letter or digit.",
          ),
          profile_fields.new_password("Password", fields.password, Password),
          ui.content_container([
            case fields.password, fields.problem {
              "", reason if reason != "" ->
                ui.help_text("Re-enter your password to try again.")
              _, _ -> element.none()
            },
            profile_fields.optional(fields.profile, JoinField),
            notice(fields.problem, ""),
            ui.submit(
              "Create account",
              ui.ColorTeal,
              join_button_state(fields, pending),
            ),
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
        ui.button_link("Go to jst.dev", routes.Index, ui.ColorTeal, False),
      ]),
    ]
  }
}
