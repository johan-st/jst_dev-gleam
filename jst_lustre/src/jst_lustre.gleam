// IMPORTS ---------------------------------------------------------------------

import article.{type Article, ArticleV1}
import article_feed
import birl
import games/board
import games/grid
import games/grid_live as live_grid
import games/hnefatafl as game
import games/lobby
import gleam/dict.{type Dict}
import gleam/dynamic/decode
import gleam/int
import gleam/json
import gleam/list
import gleam/option.{type Option, None, Some}
import gleam/result
import sync
import view/ui

// removed unused order import (sorting moved to page modules)
import gleam/set.{type Set}
import gleam/string
import gleam/uri.{type Uri}

import chat
import keyboard as key
import lustre
import lustre/attribute.{type Attribute} as attr
import lustre/effect.{type Effect}
import lustre/element.{type Element}
import lustre/element/html
import lustre/event
import lustre_websocket as ws
import modem
import plinth/browser/event as p_event
import routes.{type Route}
import session.{type Session}
import utils/dom_utils
import utils/error_string
import utils/http.{type HttpError}
import utils/jot_to_lustre
import utils/mouse
import utils/notification.{type NotificationResponse}
import utils/password
import utils/remote_data.{
  type RemoteData, Errored, Loaded, NotInitialized, Pending,
} as rd
import utils/short_url.{type ShortUrl}
import utils/url as url_utils
import utils/user
import utils/window_events
import view/icon
import view/page
import view/page/about
import view/page/access
import view/page/article as view_article
import view/page/article_list
import view/page/chat_index
import view/page/chat_room
import view/page/debug as page_debug
import view/page/grid as grid_page
import view/page/grid_live as live_grid_page
import view/page/hnefatafl
import view/page/index
import view/page/profile_notifications as alerts
import view/page/service_tools as tools
import view/page/url_index
import view/page/url_list
import view/profile_fields

@external(javascript, "./app.ffi.mjs", "release_info")
fn release_info() -> #(String, String)

@external(javascript, "./app.ffi.mjs", "clipboard_copy")
fn clipboard_copy(text: String) -> Nil

@external(javascript, "./app.ffi.mjs", "set_timeout")
fn set_timeout(callback: fn() -> Nil, delay: Int) -> Nil

@external(javascript, "./app.ffi.mjs", "close_site_socket")
fn close_site_socket(socket: ws.WebSocket) -> Nil

@external(javascript, "./diagnostics.ffi.mjs", "report")
fn report_issue(event: String) -> Nil

fn site_issue(event: String) -> Effect(msg) {
  effect.from(fn(_) { report_issue(event) })
}

type SaveStatus {
  Ready
  Saving
  Saved(String)
  SaveFailed(String)
}

/// In-memory example values for the component catalog.
pub opaque type Samples {
  Samples(
    email: String,
    error_field: String,
    description: String,
    role: String,
    round: String,
    budget: String,
    search: String,
    public_account: Bool,
    choice: Bool,
    cell_selected: Bool,
    choice_sound: Bool,
    act: Bool,
    can_delegate: Bool,
    scope_open: Bool,
    personal: Bool,
    global: Bool,
    expanded: Bool,
    plain_expanded: Bool,
    panel_help: Bool,
    panel_sound: Bool,
    preview: chat.Model,
    private_actions: Bool,
    private_reaction: String,
    private_editor: Option(String),
    private_draft: String,
    private_reply: String,
    selected_file: chat.Attachment,
    copied: Bool,
    modal_open: Bool,
    username: String,
  )
}

fn initial_samples() -> Samples {
  Samples(
    email: "user@example.com",
    error_field: "",
    description: "Sample content",
    role: "User",
    round: "2",
    budget: "400",
    search: "",
    public_account: True,
    choice: True,
    cell_selected: False,
    choice_sound: True,
    act: False,
    can_delegate: False,
    scope_open: True,
    personal: True,
    global: False,
    expanded: False,
    plain_expanded: False,
    panel_help: False,
    panel_sound: True,
    selected_file: chat.Empty,
    private_actions: False,
    private_editor: None,
    private_reaction: "",
    private_draft: "",
    private_reply: "Yes, I’m here.",
    preview: chat.Model(
      ..chat.init("sample"),
      status: chat.Online,
      can_send: True,
      unread: 2,
      posts: [
        chat.Post(
          "3",
          "That was close!",
          False,
          120_000,
          "Guest Y4K2",
          "spectator",
          "",
          chat.plain,
        ),
        chat.Post(
          "2",
          "I nearly missed it.",
          True,
          60_000,
          "",
          "defenders",
          "",
          chat.plain,
        ),
        chat.Post(
          "1",
          "Watch the left edge.",
          False,
          0,
          "Ola",
          "attackers",
          "",
          chat.plain,
        ),
      ],
    ),
    copied: False,
    modal_open: False,
    username: "",
  )
}

type Model {
  Model(
    base_uri: Uri,
    build: String,
    deploy_version: String,
    access: access.Model,
    route: Route,
    dashboard_initial: Option(String),
    game: game.Model,
    grid: live_grid.Model,
    lobby: lobby.Model,
    session: Session,
    session_generation: Int,
    djot_demo_content: String,
    edit_view_mode: EditViewMode,
    profile_menu_open: Bool,
    samples: Samples,
    notice: SaveStatus,
    delete_confirmation: Option(#(String, Msg)),
    copy_feedback: Option(String),
    expanded_urls: Set(String),
    login_form_open: Bool,
    login_username: String,
    login_password: String,
    login_loading: Bool,
    login_failed: Bool,
    // Notification form fields
    notification_form_message: String,
    notification_sending: Bool,
    // Profile page state
    profile_user: RemoteData(user.UserFull, HttpError),
    profile_notifications: alerts.Model,
    profile_form: user.Fields,
    profile_form_unlisted: Bool,
    profile_form_new_password: String,
    profile_form_confirm_password: String,
    profile_form_old_password: String,
    profile_save: SaveStatus,
    password_save: SaveStatus,
    // Debug realtime state
    debug_connected: Bool,
    debug_targets: Set(String),
    debug_latest: Dict(String, String),
    debug_counts: Dict(String, Int),
    debug_expanded: Set(String),
    debug_ws_retries: Int,
    debug_ws_status: String,
    debug_ws_msg_count: Int,
    // Sync
    site_ws_started: Bool,
    site_generation: Int,
    site_socket: Option(ws.WebSocket),
    article_feed: article_feed.Feed,
    article_kv: sync.KV(String, article.Article),
    article_edits: Dict(String, Article),
    short_url_kv: sync.KV(String, short_url.ShortUrl),
    drafts: Dict(String, chat.Draft),
    inbox: chat.Model,
    chat_join: String,
    chat: chat.Model,
    tools: tools.Model,
    sub_time: sync.Subscription(chat.TimeMsg),
    short_url_form_short_code: String,
    short_url_form_target_url: String,
    short_url_save: SaveStatus,
  )
}

// TODO: implement realtime.Data
// LiveData needs states for idle, replaying, in sync, and error.
// All states might need to keep the data. Even idle states might have data that can be used (offline)
// It needs to keep track of the last known rev (for resuming)
// Buffering messages to be sent later should be done with CRDTs somwhere else?
// Note on CRDTs: we have a global time subject so a LWW with a deterministic per second reesolution should be enough.

pub type EditViewMode {
  EditViewModeEdit
  EditViewModePreview
}

// UPDATE ----------------------------------------------------------------------

pub type Msg {
  SessionBound(Int, Msg)
  AccessMsg(access.Msg)
  GameMsg(game.Msg)
  GridMsg(live_grid.Msg)
  LobbyMsg(lobby.Msg)
  LocationChanged(uri: Uri)
  Navigate(uri: Uri)
  DashboardFilters(uri: Uri)
  RetryProfile
  SampleHome(fn(Samples) -> Samples)
  ProfileMenuToggled
  UiModalToggled
  SampleChanged(fn(Samples) -> Samples)
  SampleAttachment(chat.Msg)
  ProfileMenuAction(msg: Msg)
  ArticleDraftChanged(String, fn(article.Draft) -> article.Draft)
  ArticleDraftSaved(Int, Article, Article, Result(Article, HttpError))
  ArticleUpdateResponse(Int, Result(Article, HttpError))
  ArticleDraftSaveClicked(String)
  ArticleDraftDiscardClicked(String)
  ArticleCreateClicked
  ArticleCreateResponse(generation: Int, result: Result(Article, HttpError))
  ArticleDeleteClicked(article: Article)
  ArticleDeleteConfirmClicked(article: Article)
  ArticleDeleteCancelClicked
  ArticleDeleteResponse(
    generation: Int,
    id: String,
    slug: String,
    result: Result(String, HttpError),
  )
  ArticlePublishClicked(article: Article)
  ArticleUnpublishClicked(article: Article)
  AuthLoginResponse(result: Result(session.Session, HttpError))
  AuthLogoutClicked
  AuthLogoutResponse(result: Result(String, HttpError))
  SessionChanged
  AuthCheckResponse(generation: Int, result: Result(session.Session, HttpError))
  AuthRefreshTimerFired
  AuthRefreshResponse(result: Result(session.Session, HttpError))
  DjotDemoContentUpdated(content: String)
  ShortUrlCreateClicked
  ShortUrlCreateResponse(result: Result(ShortUrl, HttpError))
  ShortUrlDeleteClicked(id: String)
  ShortUrlDeleteResponse(id: String, result: Result(String, HttpError))
  ShortUrlDeleteConfirmClicked(id: String)
  ShortUrlDeleteCancelClicked
  ShortUrlFormShortCodeUpdated(text: String)
  ShortUrlFormTargetUrlUpdated(text: String)
  ShortUrlCopyClicked(short_code: String)
  ShortUrlCopyFeedbackCleared
  ShortUrlToggleActiveClicked(id: String, is_active: Bool)
  ShortUrlToggleActiveResponse(id: String, result: Result(ShortUrl, HttpError))
  ShortUrlToggleExpanded(id: String)
  EditViewModeToggled
  LoginFormToggled
  LoginUsernameUpdated(String)
  LoginPasswordUpdated(String)
  LoginFormSubmitted

  // Keyboard events
  KeyboardDown(p_event.Event(p_event.UIEvent(p_event.KeyboardEvent)))
  KeyboardUp(p_event.Event(p_event.UIEvent(p_event.KeyboardEvent)))

  // Other events
  WindowUnfocused

  // Notifications
  NotificationFormMessageUpdated(String)
  NotificationSendClicked
  NotificationSendResponse(Result(NotificationResponse, HttpError))

  // UI Components
  NoOp

  // Profile
  ProfileMeGot(String, Result(user.UserFull, HttpError))
  ProfileNotifications(String, alerts.Msg)
  ProfileEdited(user.Edit)
  ProfilePublicChanged(Bool)
  ProfileFormNewPasswordUpdated(String)
  ProfileFormConfirmPasswordUpdated(String)
  ProfileFormOldPasswordUpdated(String)
  ProfileSaveClicked
  ProfileSaveResponse(String, Result(user.UserUpdateResponse, HttpError))
  ProfileChangePasswordClicked
  ProfileChangePasswordResponse(
    String,
    Result(user.UserUpdateResponse, HttpError),
  )

  // Debug realtime
  DebugWsIncoming(String)
  DebugWsOpen(ws.WebSocket)
  DebugToggleExpanded(String)
  DebugWsClosed
  DebugWsReconnect
  DebugWsDoConnect
  DebugStatus(String)

  InboxMsg(chat.Msg)
  ChatMsg(chat.Msg)
  ToolMsg(tools.Msg)

  // Sync
  WebSocketMsg(Int, ws.WebSocketEvent)
  RetrySiteSocket(Int)
}

// Authentication belongs to the socket upgrade. Retire the last audience
// before applying any more socket frames or HTTP acknowledgements.
fn update_site(model: Model, msg: Msg) -> #(Model, Effect(Msg)) {
  let #(next, effects) = update(model, msg)
  let effects = case msg {
    ShortUrlCreateClicked
    | ShortUrlDeleteConfirmClicked(_)
    | ShortUrlToggleActiveClicked(_, _)
    | NotificationSendClicked
    | ProfileSaveClicked
    | ProfileChangePasswordClicked
    | LoginFormSubmitted ->
      effect.map(effects, SessionBound(model.session_generation, _))
    _ -> effects
  }
  let effects = access.with_cleanup(model.access, next.access, effects)
  let changed =
    session.subject(model.session) != session.subject(next.session)
    || session.permissions(model.session) != session.permissions(next.session)
    || session.wide(model.session) != session.wide(next.session)
    || { model.session != session.Pending && next.session == session.Pending }
  let clear_grid = changed && model.session != session.Pending
  let #(next, effects) = case
    clear_grid || { model.route == routes.Grid && next.route != routes.Grid }
  {
    True -> {
      let #(room, fx) = live_grid.leave(next.grid, clear_grid)
      #(Model(..next, grid: room), effect.batch([effects, effect.map(fx, GridMsg)]))
    }
    False -> #(next, effects)
  }
  let #(next, effects) = case changed {
    True -> {
      let close = stop_site_socket(model.site_socket)
      let next =
        Model(
          ..next,
          site_ws_started: False,
          site_socket: None,
          site_generation: next.site_generation + 1,
          short_url_kv: reset_urls(next.short_url_kv),
          debug_latest: dict.new(),
          article_feed: article_feed.new(),
          article_kv: article_feed.reset(next.article_kv),
          article_edits: dict.new(),
          session_generation: case next.session {
            session.Pending -> next.session_generation
            _ -> next.session_generation + 1
          },
        )
      let #(next, open) = ensure_site_socket(next)
      #(next, effect.batch([effects, close, open]))
    }
    // Renew the upgraded credential before the old token expires. Keep
    // edits and the cursor across a refresh with unchanged authority.
    False
      if model.session != session.Pending
      && model.session != next.session
      && model.site_ws_started
    -> {
      let close = stop_site_socket(model.site_socket)
      let #(next, open) = open_site_socket(next)
      #(next, effect.batch([effects, close, open]))
    }
    False
      if model.session == session.Pending && next.session != session.Pending
    -> {
      let #(next, open) = ensure_site_socket(next)
      #(next, effect.batch([effects, open]))
    }
    False -> #(next, effects)
  }
  let #(next, effects) = case
    changed
    || { model.session == session.Pending && next.session != session.Pending }
  {
    True -> {
      let #(next, sockets) = sync_chat(next)
      #(next, effect.batch([effects, sockets]))
    }
    False -> #(next, effects)
  }
  let #(games, listen) =
    lobby.sync(
      next.lobby,
      next.route == routes.Games && lobby.can_list(next.session),
      changed,
      model.session != next.session,
    )
  let choosing = is_game(next.route)
  let #(room, members) = game.sync_members(model.game, next.game, choosing)
  let conversation = case next.route, next.chat.unread {
    routes.GameRoom(_, routes.RoomChat(_), _), n if n > 0 ->
      chat.mark_read(next.chat)
    _, _ -> next.chat
  }
  let next = Model(..next, lobby: games, game: room, chat: conversation)
  let effects = effect.batch([
    effect.map(members, fn(msg) {
      SessionBound(next.session_generation, GameMsg(msg))
    }),
    effects,
    effect.map(listen, fn(msg) {
      SessionBound(next.session_generation, LobbyMsg(msg))
    }),
  ])
  // A socket reconnect does not retire the timer or pending HTTP responses.
  let effects = case session.expiry(next.session) {
    Some(expiry) if next.session != model.session ->
      effect.batch([
        effects,
        session.schedule_refresh(
          SessionBound(next.session_generation, AuthRefreshTimerFired),
          next.base_uri,
          expiry,
        ),
      ])
    _ -> effects
  }
  case next.site_socket, next.article_kv.state {
    Some(socket), sync.InSync -> {
      let key =
        article_feed.selected(
          next.route,
          next.article_kv,
          next.article_feed.focus,
        )
      case key == next.article_feed.focus {
        True -> #(next, effects)
        False -> {
          let feed = article_feed.Feed(..next.article_feed, focus: key)
          #(
            Model(..next, article_feed: feed),
            effect.batch([effects, ws.send(socket, article_feed.focus(feed))]),
          )
        }
      }
    }
    _, _ -> #(next, effects)
  }
}

// Browser location changes are the sole source of navigation state.
type History {
  Push
  Replace
}

fn write_location(
  current: Route,
  route: Route,
  action: History,
  fragment: Option(String),
) -> Effect(Msg) {
  case route {
    routes.NotFound(_) -> effect.none()
    _ if route == current && fragment == None -> effect.none()
    _ -> {
      let uri = routes.to_uri(route)
      case action {
        Push -> modem.push(uri.path, uri.query, fragment)
        Replace -> modem.replace(uri.path, uri.query, fragment)
      }
    }
  }
}

fn navigate(model: Model, route: Route) -> Effect(Msg) {
  write_location(model.route, route, Push, None)
}

// A successful deletion invalidates the detail page. A late response must
// leave the user alone if they already navigated somewhere else.
fn after_delete(model: Model, removed: Route, index: Route) -> Effect(Msg) {
  case model.route == removed {
    True -> write_location(model.route, index, Replace, None)
    False -> effect.none()
  }
}

@external(javascript, "./app.ffi.mjs", "watch_dashboard")
fn watch_dashboard(navigate: fn(String, Bool) -> Nil) -> Nil

@external(javascript, "./app.ffi.mjs", "sync_dashboard")
fn sync_dashboard() -> Nil

fn dashboard_links() -> Effect(Msg) {
  use dispatch <- effect.from
  watch_dashboard(fn(path, replace) {
    case uri.parse(path) {
      Ok(uri) ->
        dispatch(case replace {
          True -> DashboardFilters(uri)
          False -> Navigate(uri)
        })
      Error(_) -> Nil
    }
  })
}

fn is_game(route: Route) -> Bool {
  case route {
    routes.Hnefatafl | routes.GameRoom(..) -> True
    _ -> False
  }
}

// Keep the active sockets, drafts and board when moving within one room.
// New invitation fragments must still pass through the normal admission flow.
fn location_changed(model: Model, uri: Uri) -> #(Model, Effect(Msg)) {
  let route = routes.from_uri(uri)
  let next = Model(..model, route:, profile_menu_open: False)
  case model.route, route, uri.fragment {
    routes.GameRoom(id, ..), routes.GameRoom(target, _, replay), None
      if id == target
    -> {
      let #(room, effects) = game.restore(model.game, replay)
      let #(next, chat) = follow_message(model.route, Model(..next, game: room))
      #(
        next,
        effect.batch([chat, effect.map(effects, GameMsg), sync_replay(next)]),
      )
    }
    routes.ChatRoom(id, _), routes.ChatRoom(target, _), None if id == target ->
      follow_message(model.route, next)
    routes.Dashboard(_), routes.Dashboard(_), _
    | routes.Debug(_), routes.Debug(_), _
    -> #(next, effect.from(fn(_) { sync_dashboard() }))
    _, _, _ -> {
      let #(next, effects) = update_navigation(model, uri)
      let #(next, site_socket) = ensure_site_socket(next)
      let #(next, chat_socket) = navigate_chat(next, False)
      let effects = effect.batch([effects, chat_socket, site_socket])
      case is_game(model.route) || is_game(next.route) {
        False -> #(next, effects)
        True -> {
          let room = game.Model(..game_page(uri), auth: model.session)
          let attempt = case lobby.opening(model.lobby) {
            Some(reply) if reply.id == room.id -> reply.attempt
            _ -> ""
          }
          #(
            Model(..next, game: room),
            effect.batch([
              effects,
              effect.map(game.start_room(room, attempt), GameMsg),
            ]),
          )
        }
      }
    }
  }
}

// Scrubbing changes the current bookmark without adding a Back stop per move.
fn sync_replay(model: Model) -> Effect(Msg) {
  case model.route {
    routes.GameRoom(id, tab, _) ->
      write_location(
        model.route,
        routes.GameRoom(id, tab, model.game.replay),
        Replace,
        None,
      )
    _ -> effect.none()
  }
}

fn follow_message(previous: Route, model: Model) -> #(Model, Effect(Msg)) {
  case routes.message_target(previous), routes.message_target(model.route) {
    old, new if old == new -> #(model, effect.none())
    _, Some(seq) -> update_chat(model, chat.Original(seq))
    Some(_), None -> update_chat(model, chat.RestoreRoom)
    _, _ -> #(model, effect.none())
  }
}

fn open_message(model: Model, seq: String) -> #(Model, Effect(Msg)) {
  let route = routes.with_message(model.route, Some(seq))
  case route == model.route {
    True -> update_chat(model, chat.Original(seq))
    False -> #(model, navigate(model, route))
  }
}

fn update_chat(model: Model, action: chat.Msg) -> #(Model, Effect(Msg)) {
  let #(next, effects) = chat.update(model.chat, action)
  let chat_join = case next.status {
    chat.Online -> ""
    _ -> model.chat_join
  }
  let model = Model(..model, chat: next, chat_join:)
  #(model, effect.map(effects, ChatMsg))
}

fn update(model: Model, msg: Msg) -> #(Model, Effect(Msg)) {
  case msg {
    SessionBound(generation, _) if generation != model.session_generation -> #(
      model,
      effect.none(),
    )
    SessionBound(_, inner) -> update(model, inner)
    AccessMsg(action) -> {
      let #(screen, effects) = access.update(model.access, action)
      let #(model, fetch) = load_access(Model(..model, access: screen))
      #(model, effect.batch([effect.map(effects, AccessMsg), fetch]))
    }
    LobbyMsg(lobby.SessionChanged) | GameMsg(game.Status("session changed")) ->
      update(model, SessionChanged)
    LobbyMsg(action) -> {
      let #(games, effects) = lobby.update(model.lobby, action)
      let open = case
        model.route,
        lobby.opening(model.lobby),
        lobby.opening(games)
      {
        routes.Games, None, Some(reply) ->
          navigate(
            model,
            routes.GameRoom(reply.id, routes.GameLog, routes.latest),
          )
        _, _, _ -> effect.none()
      }
      #(
        Model(..model, lobby: games),
        effect.batch([
          open,
          effect.map(effects, fn(msg) {
            SessionBound(model.session_generation, LobbyMsg(msg))
          }),
        ]),
      )
    }
    GridMsg(action) -> {
      let #(room, fx) = live_grid.update(model.grid, action)
      #(Model(..model, grid: room), effect.map(fx, GridMsg))
    }
    GameMsg(game.SignIn) -> update(model, LoginFormToggled)
    GameMsg(game.Created(id, ok)) -> #(
      model,
      write_location(
        model.route,
        routes.GameRoom(id, routes.GameLog, routes.latest),
        Push,
        case ok {
          True -> None
          False -> Some("unconfirmed")
        },
      ),
    )
    GameMsg(action) -> {
      let #(next, effects) = game.update(model.game, action)
      let #(next, socket) = game_chat(Model(..model, game: next))
      #(
        next,
        effect.batch([effect.map(effects, GameMsg), socket, sync_replay(next)]),
      )
    }
    // LOGIN FORM HANDLERS
    LoginFormToggled -> {
      let new_login_form_open = !model.login_form_open
      let focus_effect = case new_login_form_open {
        True -> dom_utils.focus_and_select_element("login-username-input")
        False -> effect.none()
      }
      #(
        Model(
          ..model,
          login_form_open: new_login_form_open,
          login_failed: False,
          login_username: "",
          login_password: "",
        ),
        focus_effect,
      )
    }
    LoginUsernameUpdated(username) -> {
      #(
        Model(..model, login_username: username, login_failed: False),
        effect.none(),
      )
    }
    LoginPasswordUpdated(password) -> {
      #(
        Model(..model, login_password: password, login_failed: False),
        effect.none(),
      )
    }
    LoginFormSubmitted -> {
      case login_button_state(model) {
        ui.ButtonStateDisabled | ui.ButtonStatePending -> #(
          model,
          effect.none(),
        )
        ui.ButtonStateNormal -> {
          #(
            Model(
              ..model,
              login_loading: True,
              login_failed: False,
              session: session.Pending,
            ),
            session.login(
              AuthLoginResponse,
              model.login_username,
              model.login_password,
              model.base_uri,
            ),
          )
        }
      }
    }

    // NAVIGATION
    LocationChanged(uri) -> {
      let clean = routes.clean_replay(uri)
      case clean == uri {
        True -> location_changed(model, uri)
        // Modem reports the replacement. Admit the room only on that event.
        False -> #(model, modem.replace(clean.path, clean.query, clean.fragment))
      }
    }
    DashboardFilters(uri) -> #(
      model,
      write_location(model.route, routes.from_uri(uri), Replace, None),
    )
    Navigate(uri) -> #(
      Model(..model, profile_menu_open: False),
      write_location(model.route, routes.from_uri(uri), Push, uri.fragment),
    )
    RetryProfile -> load_profile(clear_profile(model))
    SampleHome(change) -> #(
      Model(..model, samples: change(model.samples)),
      navigate(model, routes.UiComponents(routes.Private)),
    )
    // MENU
    ProfileMenuToggled -> {
      #(
        Model(..model, profile_menu_open: !model.profile_menu_open),
        effect.none(),
      )
    }
    SampleChanged(change) -> #(
      Model(..model, samples: change(model.samples)),
      effect.none(),
    )
    SampleAttachment(action) -> {
      // The catalog uses local preparation only. Send clears the example.
      let action = case action {
        chat.Pick(..) | chat.Inspected(..) -> action
        _ -> chat.CancelFile
      }
      let #(next, effects) =
        chat.update(sample_attachment(model.samples), action)
      let samples = Samples(..model.samples, selected_file: next.attachment)
      #(Model(..model, samples:), effect.map(effects, SampleAttachment))
    }
    UiModalToggled -> #(
      Model(
        ..model,
        samples: Samples(
          ..model.samples,
          modal_open: !model.samples.modal_open,
          username: "",
        ),
      ),
      effect.none(),
    )
    ProfileMenuAction(msg) -> {
      let model = Model(..model, profile_menu_open: False)
      update(model, msg)
    }

    // Keyboard events
    KeyboardDown(ev) -> {
      #(model, effect.none())
    }

    KeyboardUp(key) -> {
      let code = p_event.code(key)
      let key = p_event.key(key)
      let key_parsed = key.parse_key(code, key)
      #(model, effect.none())
    }

    // Other events
    WindowUnfocused -> {
      #(model, effect.none())
    }

    // Keep each unsaved draft separate from incoming article snapshots.
    ArticleDraftChanged(id, change) -> {
      case dict.get(model.article_kv.data, id) {
        Error(_) -> #(model, effect.none())
        Ok(live) -> {
          let current = editing(model, live)
          let draft = article.draft_update(current, change)
          #(
            Model(
              ..model,
              article_edits: dict.insert(model.article_edits, id, draft),
            ),
            effect.none(),
          )
        }
      }
    }
    ArticleDraftDiscardClicked(id) -> {
      let model =
        Model(..model, article_edits: dict.delete(model.article_edits, id))
      case dict.get(model.article_kv.data, id) {
        Ok(live) -> #(model, navigate(model, routes.Article(live.slug)))
        Error(_) -> #(model, effect.none())
      }
    }
    ArticleDraftSaveClicked(id) -> save_article(model, id)
    ArticleDraftSaved(generation, _, _, _)
      | ArticleUpdateResponse(generation, _)
      | ArticleDeleteResponse(generation, _, _, _)
      | ArticleCreateResponse(generation, _)
      if generation != model.session_generation
    -> #(model, effect.none())
    ArticleDraftSaved(_, edit, submitted, result) -> {
      // Only clear the version we submitted. A newer edit or sign-out wins.
      let same = dict.get(model.article_edits, edit.id) == Ok(edit)
      let #(next, stored) = case result {
        Ok(saved) if same -> #(
          Model(
            ..model,
            article_edits: dict.delete(model.article_edits, edit.id),
          ),
          saved,
        )
        Ok(saved) -> #(model, saved)
        Error(_) -> {
          let notice = case same {
            True ->
              SaveFailed(
                "Could not save your article. Your edits are still in the editor.",
              )
            False -> model.notice
          }
          #(Model(..model, notice:), ArticleV1(..edit, draft: None))
        }
      }
      // A late response cannot overwrite a more recent live version.
      case dict.get(model.article_kv.data, edit.id) == Ok(submitted) {
        True -> #(put_article(next, stored), effect.none())
        False -> #(next, effect.none())
      }
    }
    ArticleUpdateResponse(_, result) -> {
      case result {
        Ok(saved_article) -> #(put_article(model, saved_article), effect.none())
        Error(_) -> #(model, effect.none())
      }
    }
    // AUTH
    AuthLoginResponse(Ok(sess)) ->
      session_changed(
        Model(
          ..model,
          game: game.clear_session(model.game),
          login_form_open: False,
          login_loading: False,
          login_failed: False,
          login_username: "",
          login_password: "",
        ),
        sess,
      )
    AuthLoginResponse(Error(_)) ->
      set_session(
        Model(..model, login_failed: True, login_loading: False),
        session.Unauthenticated,
      )
    AuthLogoutClicked | SessionChanged -> {
      // Discard the old user's data before waiting for the cookie check.
      let generation = model.session_generation + 1
      let request = case msg {
        AuthLogoutClicked ->
          session.auth_logout(AuthLogoutResponse, model.base_uri)
        _ ->
          session.auth_check(AuthCheckResponse(generation, _), model.base_uri)
      }
      let next =
        clear_user_forms(
          Model(
            ..model,
            session: session.Pending,
            session_generation: generation,
            login_form_open: False,
            login_username: "",
            login_password: "",
            login_loading: False,
            profile_menu_open: False,
          ),
        )
      // Starting a pending game closes the old socket without reconnecting.
      #(
        next,
        effect.batch([
          effect.map(chat.disconnect(), ChatMsg),
          effect.map(game.start(next.game), GameMsg),
          request,
        ]),
      )
    }
    AuthLogoutResponse(Ok(_)) -> session_changed(model, session.Unauthenticated)
    AuthLogoutResponse(Error(_)) -> set_session(model, session.Unauthenticated)
    AuthCheckResponse(generation, result) ->
      case
        generation == model.session_generation
        && model.session == session.Pending
      {
        True ->
          set_session(model, result.unwrap(result, session.Unauthenticated))
        False -> #(model, effect.none())
      }
    AuthRefreshTimerFired -> {
      case model.session {
        session.Authenticated(_) -> #(
          model,
          session.refresh(
            fn(res) {
              SessionBound(model.session_generation, AuthRefreshResponse(res))
            },
            model.base_uri,
          ),
        )
        _ -> #(model, effect.none())
      }
    }
    AuthRefreshResponse(Ok(sess)) -> {
      case session.subject(sess) == session.subject(model.session) {
        True -> set_session(model, sess)
        False -> #(model, effect.none())
      }
    }
    AuthRefreshResponse(Error(_)) -> #(model, effect.none())
    InboxMsg(chat.Requested(_, operation)) if model.inbox.pending != operation -> #(
      model,
      effect.none(),
    )
    InboxMsg(chat.Requested(id, _)) -> {
      let inbox =
        chat.Model(..chat.reset_picker(model.inbox), draft: "", pending: "")
      let model = Model(..model, inbox:)
      case model.route {
        routes.Chat | routes.Notifications(_) -> #(
          Model(..model, chat: chat.init(id)),
          navigate(model, routes.ChatRoom(id, None)),
        )
        _ -> #(model, effect.none())
      }
    }
    InboxMsg(action) -> {
      let #(next, effects) = chat.update(model.inbox, action)
      #(Model(..model, inbox: next), effect.map(effects, InboxMsg))
    }
    ChatMsg(chat.Left(id, True)) if id == model.chat.room -> #(
      Model(..model, chat: chat.init(""), drafts: dict.delete(model.drafts, id)),
      write_location(model.route, routes.Chat, Replace, None),
    )
    ChatMsg(chat.Left(id, _)) if id != model.chat.room -> #(
      model,
      effect.none(),
    )
    ChatMsg(chat.Report(seq)) -> {
      let action = case seq {
        "" -> tools.ReportRoom(model.chat.room)
        _ -> tools.ReportMessage(model.chat.room, seq)
      }
      update(model, ToolMsg(tools.Submit(action)))
    }
    ChatMsg(chat.Original(seq)) -> open_message(model, seq)
    ChatMsg(chat.Latest) -> {
      let #(model, latest) = update_chat(model, chat.Latest)
      let clear = navigate(model, routes.with_message(model.route, None))
      #(model, effect.batch([latest, clear]))
    }
    ChatMsg(action) -> update_chat(model, action)
    ToolMsg(msg) -> {
      let #(next, fx) = tools.update(model.tools, msg, model.base_uri)
      #(Model(..model, tools: next), effect.map(fx, ToolMsg))
    }
    // DJOT DEMO
    DjotDemoContentUpdated(content) -> {
      #(Model(..model, djot_demo_content: content), effect.none())
    }
    // EDIT VIEW TOGGLE
    EditViewModeToggled -> {
      let new_mode = case model.edit_view_mode {
        EditViewModeEdit -> EditViewModePreview
        EditViewModePreview -> EditViewModeEdit
      }
      #(Model(..model, edit_view_mode: new_mode), effect.none())
    }
    // ARTICLE ACTIONS
    ArticleCreateClicked -> {
      echo "article create clicked"
      // Create a new article with default values
      let new_article =
        ArticleV1(
          id: "",
          // Will be set by server
          slug: "new-article",
          revision: 1,
          author: "current-user",
          owner: "",
          // TODO: get from session
          tags: [],
          published_at: None,
          title: "",
          subtitle: "",
          leading: "",
          content: "",
          draft: None,
        )
      #(
        model,
        article.article_create(
          ArticleCreateResponse(model.session_generation, _),
          new_article,
          model.base_uri,
          string.trim(model.tools.owner),
        ),
      )
    }
    ArticleCreateResponse(_, result) -> {
      case result {
        Ok(created_article) -> {
          let model = case article.can_view(created_article, model.session) {
            True -> put_article(model, created_article)
            False -> model
          }
          #(
            model,
            navigate(
              model,
              case
                article.can_view(created_article, model.session)
                && article.can_edit(created_article, model.session)
              {
                True -> routes.ArticleEdit(created_article.id)
                False -> routes.Articles
              },
            ),
          )
        }
        Error(err) -> {
          #(
            Model(..model, notice: SaveFailed(error_string.http_error(err))),
            effect.none(),
          )
        }
      }
    }
    ArticleDeleteClicked(article) -> {
      #(
        Model(
          ..model,
          delete_confirmation: Some(#(
            article.id,
            ArticleDeleteConfirmClicked(article),
          )),
        ),
        effect.none(),
      )
    }
    ArticleDeleteConfirmClicked(article) -> {
      #(
        Model(..model, delete_confirmation: None),
        article.article_delete(
          ArticleDeleteResponse(
            model.session_generation,
            article.id,
            article.slug,
            _,
          ),
          article.id,
          model.base_uri,
        ),
      )
    }
    ArticleDeleteCancelClicked -> {
      #(Model(..model, delete_confirmation: None), effect.none())
    }
    ArticleDeleteResponse(_, id, slug, result) -> {
      case result {
        Ok(_) -> {
          let updated_articles =
            model.article_kv.data
            |> dict.delete(id)
          #(
            Model(
              ..model,
              article_kv: model.article_kv |> sync.kv_set_data(updated_articles),
              article_edits: dict.delete(model.article_edits, id),
            ),
            after_delete(model, routes.Article(slug), routes.Articles),
          )
        }
        Error(_) -> #(model, effect.none())
      }
    }
    ArticlePublishClicked(article) -> {
      echo "article publish clicked"
      let updated_article = ArticleV1(..article, published_at: Some(birl.now()))
      #(
        model,
        article.article_update(
          ArticleUpdateResponse(model.session_generation, _),
          updated_article,
          model.base_uri,
        ),
      )
    }
    ArticleUnpublishClicked(article) -> {
      echo "article unpublish clicked"
      #(
        model,
        article.article_update(
          ArticleUpdateResponse(model.session_generation, _),
          ArticleV1(..article, published_at: None),
          model.base_uri,
        ),
      )
    }
    // SHORT URLS
    ShortUrlCreateClicked -> {
      let short_code = model.short_url_form_short_code
      let target_url = model.short_url_form_target_url
      let #(is_valid, _) = url_utils.validate_target_url(target_url)
      let allowed = session.permission_any(model.session, ["url.create"])
      case is_valid, allowed, model.short_url_save {
        True, True, status if status != Saving -> {
          let req =
            short_url.ShortUrlCreateRequest(
              short_code: short_code,
              target_url: target_url,
            )
          #(
            Model(..model, short_url_save: Saving),
            short_url.create_short_url(
              ShortUrlCreateResponse,
              model.base_uri,
              req,
              string.trim(model.tools.owner),
            ),
          )
        }
        _, _, _ -> #(model, effect.none())
      }
    }
    ShortUrlCreateResponse(result) -> {
      case result {
        Ok(short_url) -> {
          // A create-only grant returns the new code but does not grant list
          // or detail access. Keep the receipt independent of the live feed.
          let kv = model.short_url_kv
          let readable =
            session.allowed(model.session, short_url.created_by, "url.read")
          #(
            Model(
              ..model,
              short_url_save: Saved(short_url.short_code),
              short_url_form_short_code: "",
              short_url_form_target_url: "",
              short_url_kv: case readable {
                True ->
                  sync.kv_set_data(
                    kv,
                    dict.insert(kv.data, short_url.id, short_url),
                  )
                False -> kv
              },
            ),
            effect.none(),
          )
        }
        Error(err) -> #(
          Model(
            ..model,
            short_url_save: SaveFailed(url_index.creation_error(err)),
          ),
          effect.none(),
        )
      }
    }
    ShortUrlDeleteClicked(id) -> {
      #(
        Model(
          ..model,
          delete_confirmation: Some(#(id, ShortUrlDeleteConfirmClicked(id))),
        ),
        effect.none(),
      )
    }
    ShortUrlDeleteConfirmClicked(id) -> {
      #(
        Model(..model, delete_confirmation: None),
        short_url.delete_short_url(
          fn(result) { ShortUrlDeleteResponse(id, result) },
          model.base_uri,
          id,
        ),
      )
    }
    ShortUrlDeleteCancelClicked -> {
      #(Model(..model, delete_confirmation: None), effect.none())
    }
    ShortUrlDeleteResponse(id, result) -> {
      case result {
        Ok(_) -> {
          let updated_short_urls =
            model.short_url_kv.data
            |> dict.delete(id)
          #(
            Model(
              ..model,
              short_url_kv: model.short_url_kv
                |> sync.kv_set_data(updated_short_urls),
            ),
            after_delete(model, routes.UrlShortInfo(id), routes.UrlShortIndex),
          )
        }
        Error(_) -> #(model, effect.none())
        // TODO: Handle error
      }
    }

    ShortUrlFormShortCodeUpdated(text) -> {
      #(
        Model(..model, short_url_form_short_code: text, short_url_save: Ready),
        effect.none(),
      )
    }
    ShortUrlFormTargetUrlUpdated(text) -> {
      #(
        Model(..model, short_url_form_target_url: text, short_url_save: Ready),
        effect.none(),
      )
    }
    ShortUrlCopyClicked(short_code) -> {
      clipboard_copy(url_index.public_link(short_code))
      #(
        Model(..model, copy_feedback: Some(short_code)),
        effect.from(fn(dispatch) {
          // Clear feedback after 2 seconds
          set_timeout(fn() { dispatch(ShortUrlCopyFeedbackCleared) }, 2000)
        }),
      )
    }
    ShortUrlCopyFeedbackCleared -> {
      #(Model(..model, copy_feedback: None), effect.none())
    }
    ShortUrlToggleActiveClicked(id, is_active) -> {
      let update_req =
        short_url.ShortUrlUpdateRequest(id: id, is_active: Some(!is_active))
      #(
        model,
        short_url.update_short_url(
          fn(result) { ShortUrlToggleActiveResponse(id, result) },
          model.base_uri,
          update_req,
        ),
      )
    }
    ShortUrlToggleActiveResponse(id, result) -> {
      case result {
        Ok(updated_url) -> {
          let updated_short_urls =
            model.short_url_kv.data
            |> dict.insert(id, updated_url)
          #(
            Model(
              ..model,
              short_url_kv: model.short_url_kv
                |> sync.kv_set_data(updated_short_urls),
            ),
            effect.none(),
          )
        }
        Error(_) -> #(model, effect.none())
      }
    }
    ShortUrlToggleExpanded(id) -> {
      let updated_expanded_urls = case set.contains(model.expanded_urls, id) {
        True -> set.delete(model.expanded_urls, id)
        False -> set.insert(model.expanded_urls, id)
      }
      #(Model(..model, expanded_urls: updated_expanded_urls), effect.none())
    }
    // NOTIFICATION HANDLERS
    NotificationFormMessageUpdated(message) -> {
      #(
        Model(..model, notification_form_message: message, notice: Ready),
        effect.none(),
      )
    }
    NotificationSendClicked if model.notification_sending -> #(
      model,
      effect.none(),
    )
    NotificationSendClicked -> {
      case string.trim(model.notification_form_message) {
        "" -> #(model, effect.none())
        message -> {
          let request = notification.create_notification_request(message)
          #(
            Model(..model, notification_sending: True),
            notification.send_notification(
              NotificationSendResponse,
              model.base_uri,
              request,
            ),
          )
        }
      }
    }
    NotificationSendResponse(result) -> {
      case result {
        Ok(_response) -> {
          #(
            Model(
              ..model,
              notification_sending: False,
              notification_form_message: "",
              notice: Saved("Message sent."),
            ),
            effect.none(),
          )
        }
        Error(err) -> {
          #(
            Model(
              ..model,
              notification_sending: False,
              notice: SaveFailed(notification.contact_error(err)),
            ),
            effect.none(),
          )
        }
      }
    }
    // PROFILE
    ProfileNotifications(subject, action) -> {
      // Discard late replies after logout, account changes or navigation.
      case session.subject(model.session), model.route {
        Some(current), routes.Profile if current == subject -> {
          let #(next, effects) =
            alerts.update(
              model.profile_notifications,
              action,
              model.base_uri,
              subject,
            )
          #(
            Model(..model, profile_notifications: next),
            effect.map(effects, ProfileNotifications(subject, _)),
          )
        }
        _, _ -> #(model, effect.none())
      }
    }
    ProfileMeGot(subject, result) -> {
      case model.route, session.subject(model.session), model.profile_user {
        routes.Profile, Some(id), Pending(_, _) if id == subject -> {
          let next = case result {
            Ok(profile) if profile.id == id ->
              Model(
                ..model,
                profile_user: rd.to_loaded(model.profile_user, profile),
                profile_form: profile.fields,
                profile_form_unlisted: profile.unlisted,
              )
            Ok(_) ->
              Model(
                ..model,
                profile_user: rd.to_errored(
                  model.profile_user,
                  http.Unauthorized,
                ),
              )
            Error(err) ->
              Model(
                ..model,
                profile_user: rd.to_errored(model.profile_user, err),
              )
          }
          #(next, effect.none())
        }
        _, _, _ -> #(model, effect.none())
      }
    }
    ProfileEdited(change) -> #(
      Model(
        ..model,
        profile_form: user.edit(model.profile_form, change),
        profile_save: edited(model.profile_save),
      ),
      effect.none(),
    )
    ProfilePublicChanged(public) -> #(
      Model(
        ..model,
        profile_form_unlisted: !public,
        profile_save: edited(model.profile_save),
      ),
      effect.none(),
    )
    ProfileFormNewPasswordUpdated(text) -> #(
      Model(
        ..model,
        profile_form_new_password: text,
        password_save: edited(model.password_save),
      ),
      effect.none(),
    )
    ProfileFormConfirmPasswordUpdated(text) -> #(
      Model(
        ..model,
        profile_form_confirm_password: text,
        password_save: edited(model.password_save),
      ),
      effect.none(),
    )
    ProfileFormOldPasswordUpdated(text) -> #(
      Model(
        ..model,
        profile_form_old_password: text,
        password_save: edited(model.password_save),
      ),
      effect.none(),
    )
    ProfileSaveClicked -> {
      case model.profile_user, profile_save_state(model) {
        Loaded(profile, _, _), ui.ButtonStateNormal -> {
          let req =
            user.ChangeProfile(
              profile,
              model.profile_form,
              model.profile_form_unlisted,
            )
          #(
            Model(..model, profile_save: Saving),
            user.user_update(
              ProfileSaveResponse(profile.id, _),
              model.base_uri,
              profile.id,
              req,
            ),
          )
        }
        _, _ -> #(model, effect.none())
      }
    }
    ProfileSaveResponse(id, result) -> {
      case model.profile_user, model.profile_save {
        Loaded(profile, _, _), Saving if profile.id == id -> {
          let next = case result {
            Ok(updated) if updated.id == id -> {
              let saved = user.saved_profile(profile, updated)
              Model(
                ..model,
                profile_form: saved.fields,
                profile_save: Saved("Profile updated."),
                profile_user: rd.to_loaded(NotInitialized, saved),
              )
            }
            _ ->
              Model(
                ..model,
                profile_save: SaveFailed(
                  "Could not save your profile. Check your changes and try again.",
                ),
              )
          }
          #(next, effect.none())
        }
        _, _ -> #(model, effect.none())
      }
    }
    ProfileChangePasswordClicked -> {
      case model.profile_user, password_save_state(model) {
        Loaded(profile, _, _), ui.ButtonStateNormal -> {
          let req =
            user.ChangePassword(
              model.profile_form_old_password,
              model.profile_form_new_password,
            )
          #(
            Model(..model, password_save: Saving),
            user.user_update(
              ProfileChangePasswordResponse(profile.id, _),
              model.base_uri,
              profile.id,
              req,
            ),
          )
        }
        _, _ -> #(model, effect.none())
      }
    }
    ProfileChangePasswordResponse(id, result) -> {
      case model.profile_user, model.password_save {
        Loaded(profile, _, _), Saving if profile.id == id -> {
          let next = case result {
            Ok(updated) if updated.id == id && updated.password_changed ->
              Model(
                ..model,
                password_save: Saved("Password changed successfully."),
                profile_form_old_password: "",
                profile_form_new_password: "",
                profile_form_confirm_password: "",
              )
            _ ->
              Model(
                ..model,
                password_save: SaveFailed(
                  "Could not change your password. Check your current password and try again.",
                ),
              )
          }
          #(next, effect.none())
        }
        _, _ -> #(model, effect.none())
      }
    }
    NoOp -> #(model, effect.none())
    // Debug realtime messages
    DebugWsOpen(_sock) -> {
      #(model, effect.none())
    }
    DebugWsClosed -> #(
      Model(..model, debug_connected: False, debug_ws_status: "Disconnected"),
      effect.from(fn(dispatch) { dispatch(DebugWsReconnect) }),
    )
    DebugWsReconnect -> {
      // attempt reconnection with backoff, reset retries on success (handled in DebugWsOpen)
      let retries = model.debug_ws_retries + 1
      let delay_ms = case retries {
        1 -> 50
        2 -> 250
        3 -> 750
        4 -> 1500
        5 -> 3000
        _ -> 5000
      }
      let model =
        Model(
          ..model,
          debug_ws_retries: retries,
          debug_ws_status: "Reconnecting...",
        )
      #(
        model,
        effect.from(fn(dispatch) {
          set_timeout(fn() { dispatch(DebugWsDoConnect) }, delay_ms)
        }),
      )
    }
    DebugStatus(s) -> #(Model(..model, debug_ws_status: s), effect.none())
    DebugWsDoConnect -> #(
      Model(..model, debug_ws_status: "Connecting..."),
      ws.init("/ws", fn(ev) {
        case ev {
          ws.InvalidUrl -> DebugStatus("Invalid WS URL")
          ws.OnOpen(sock) -> DebugWsOpen(sock)
          ws.OnTextMessage(text) -> DebugWsIncoming(text)
          ws.OnBinaryMessage(_) -> NoOp
          ws.OnClose(_) -> DebugWsClosed
        }
      }),
    )
    DebugToggleExpanded(tgt) -> {
      let expanded = case set.contains(model.debug_expanded, tgt) {
        True -> set.delete(model.debug_expanded, tgt)
        False -> set.insert(model.debug_expanded, tgt)
      }
      #(Model(..model, debug_expanded: expanded), effect.none())
    }
    DebugWsIncoming(raw) -> {
      // Only decode the target; store raw JSON as latest message for display
      let decoder = {
        use target <- decode.field("target", decode.string)
        decode.success(target)
      }
      let parsed = json.parse(from: raw, using: decoder)
      case parsed {
        Ok(target) -> {
          let latest = dict.insert(model.debug_latest, target, raw)
          let targets = set.insert(model.debug_targets, target)
          let prev_count = case dict.get(model.debug_counts, target) {
            Ok(c) -> c
            Error(Nil) -> 0
          }
          let counts = dict.insert(model.debug_counts, target, prev_count + 1)
          let was_expanded = set.contains(model.debug_expanded, target)
          let expanded = case was_expanded {
            True -> set.insert(model.debug_expanded, target)
            False -> model.debug_expanded
          }
          #(
            Model(
              ..model,
              debug_latest: latest,
              debug_targets: targets,
              debug_connected: True,
              debug_expanded: expanded,
              debug_counts: counts,
            ),
            effect.none(),
          )
        }
        Error(_) -> #(model, effect.none())
      }
    }
    // Sync ----------------------------------------------------------------------
    RetrySiteSocket(generation) -> {
      case model.site_socket {
        None if generation == model.site_generation -> open_site_socket(model)
        _ -> #(model, effect.none())
      }
    }
    WebSocketMsg(generation, msg) if generation != model.site_generation -> {
      case msg {
        ws.OnOpen(w) -> #(model, effect.from(fn(_) { close_site_socket(w) }))
        _ -> #(model, effect.none())
      }
    }
    WebSocketMsg(generation, msg) -> {
      case msg {
        ws.OnTextMessage(text) -> {
          case json.parse(from: text, using: sync.decoder_envelope()) {
            Ok(sync.Envelope("sub_msg", "time.seconds", body:)) -> {
              let sub = model.sub_time |> sync.sub_ws_text_message(body)
              #(Model(..model, sub_time: sub), effect.none())
            }
            Ok(sync.Envelope("article_reset", "article", _)) -> #(
              Model(
                ..model,
                article_feed: article_feed.new(),
                article_kv: article_feed.reset(model.article_kv),
              ),
              effect.none(),
            )
            Ok(sync.Envelope(op, "article", body:))
              if op == "kv_msg" || op == "article_body"
            -> {
              let #(feed, kv) =
                article_feed.receive(
                  model.article_feed,
                  model.article_kv,
                  body,
                  op == "article_body",
                )
              let recover = case kv.state, model.site_socket {
                sync.KVError(_), Some(socket) ->
                  effect.from(fn(_) { close_site_socket(socket) })
                _, _ -> effect.none()
              }
              #(Model(..model, article_kv: kv, article_feed: feed), recover)
            }
            Ok(sync.Envelope("kv_msg", "url_short", body:)) -> {
              let #(kv, effect) =
                model.short_url_kv |> sync.kv_ws_text_message(body)
              #(Model(..model, short_url_kv: kv), effect)
            }
            Error(_) -> #(model, site_issue("site_decode_failed"))
            Ok(_) -> #(model, site_issue("site_unknown_frame"))
          }
        }
        ws.InvalidUrl -> {
          let kv_article =
            sync.KV(..model.article_kv, state: sync.KVError("Invalid URL"))
          let kv_short_url =
            sync.KV(..model.short_url_kv, state: sync.KVError("Invalid URL"))
          let sub_time =
            sync.Subscription(
              ..model.sub_time,
              state: sync.KVError("Invalid URL"),
            )
          #(
            Model(
              ..model,
              article_kv: kv_article,
              short_url_kv: kv_short_url,
              sub_time: sub_time,
            ),
            effect.none(),
          )
        }
        ws.OnBinaryMessage(_) -> {
          let kv_article =
            sync.KV(
              ..model.article_kv,
              state: sync.KVError("Binary message not supported"),
            )
          let kv_short_url =
            sync.KV(
              ..model.short_url_kv,
              state: sync.KVError("Binary message not supported"),
            )
          let sub_time =
            sync.Subscription(
              ..model.sub_time,
              state: sync.KVError("Binary message not supported"),
            )
          #(
            Model(
              ..model,
              article_kv: kv_article,
              short_url_kv: kv_short_url,
              sub_time: sub_time,
            ),
            effect.none(),
          )
        }
        ws.OnClose(ws.PolicyViolated) -> update(model, SessionChanged)
        ws.OnClose(reason) -> {
          let #(kv_article, effect) = sync.kv_ws_close(model.article_kv, reason)
          let #(kv_short_url, effect_short_url) =
            sync.kv_ws_close(model.short_url_kv, reason)
          let #(sub_time, effect_sub_time) =
            sync.sub_ws_close(model.sub_time, reason)
          let model =
            Model(
              ..model,
              article_kv: kv_article,
              short_url_kv: kv_short_url,
              sub_time: sub_time,
            )
          let effect = effect.batch([effect, effect_short_url, effect_sub_time])
          #(
            Model(..model, site_socket: None),
            effect.batch([
              effect,
              site_issue("site_socket_closed"),
              effect.from(fn(dispatch) {
                set_timeout(fn() { dispatch(RetrySiteSocket(generation)) }, 500)
              }),
            ]),
          )
        }
        ws.OnOpen(w) -> {
          let cursor = model.article_feed.cursor
          let kv_article = case cursor {
            "" -> article_feed.reset(model.article_kv)
            _ -> sync.KV(..model.article_kv, state: sync.Connecting)
          }
          let effect = ws.send(w, article_feed.watch(cursor))
          let model =
            Model(
              ..model,
              site_socket: Some(w),
              article_feed: article_feed.Feed(..model.article_feed, focus: ""),
            )
          let #(kv_short_url, effect_short_url) =
            sync.kv_ws_open(reset_urls(model.short_url_kv), w)
          let #(sub_time, effect_sub_time) = sync.sub_ws_open(model.sub_time, w)
          let model =
            Model(
              ..model,
              article_kv: kv_article,
              short_url_kv: kv_short_url,
              sub_time: sub_time,
            )
          let effect = effect.batch([effect, effect_short_url, effect_sub_time])
          #(model, effect)
        }
      }
    }
  }
}

// Keep edits out of the live projection, even while the socket reconnects.
fn editing(model: Model, live: Article) -> Article {
  case dict.get(model.article_edits, live.id) {
    Ok(edit) -> edit
    Error(_) -> article.with_draft(live).0
  }
}

fn put_article(model: Model, item: Article) -> Model {
  case dict.get(model.article_kv.data, item.id) {
    Ok(live) if live.revision > item.revision -> model
    _ -> {
      let data = dict.insert(model.article_kv.data, item.id, item)
      let loaded =
        dict.insert(model.article_feed.loaded, item.id, item.revision)
      Model(
        ..model,
        article_kv: sync.kv_set_data(model.article_kv, data),
        article_feed: article_feed.Feed(..model.article_feed, loaded:),
      )
    }
  }
}

fn save_article(model: Model, id: String) -> #(Model, Effect(Msg)) {
  case dict.get(model.article_kv.data, id) {
    Error(_) -> #(model, effect.none())
    Ok(live) -> {
      let edit = editing(model, live)
      case ArticleV1(..edit, draft: None) == live, edit.draft {
        False, _ -> #(
          Model(
            ..model,
            notice: SaveFailed(
              "This article changed while you were editing. Copy your edits before discarding the draft to see the latest version.",
            ),
          ),
          effect.none(),
        )
        True, Some(draft) -> {
          let submitted =
            ArticleV1(
              ..live,
              slug: article.draft_slug(draft),
              title: article.draft_title(draft),
              leading: article.draft_leading(draft),
              subtitle: article.draft_subtitle(draft),
              content: article.draft_content(draft),
            )
          let next =
            Model(
              ..model,
              article_edits: dict.insert(model.article_edits, id, edit),
            )
          #(
            put_article(next, submitted),
            effect.batch([
              article.article_update(
                ArticleDraftSaved(model.session_generation, edit, submitted, _),
                submitted,
                model.base_uri,
              ),
              navigate(model, routes.Article(submitted.slug)),
            ]),
          )
        }
        True, None -> #(model, effect.none())
      }
    }
  }
}

// Games manage their own connections.
fn ensure_site_socket(model: Model) -> #(Model, Effect(Msg)) {
  case model.site_ws_started, model.route, model.session {
    True, _, _
    | _, routes.Games, _
    | _, routes.Grid, _
    | _, routes.Hnefatafl, _
    | _, routes.GameRoom(..), _
    | _, _, session.Pending
    -> #(model, effect.none())
    False, _, _ -> open_site_socket(model)
  }
}

fn stop_site_socket(socket: Option(ws.WebSocket)) -> Effect(Msg) {
  case socket {
    Some(socket) -> effect.from(fn(_) { close_site_socket(socket) })
    None -> effect.none()
  }
}

fn open_site_socket(model: Model) -> #(Model, Effect(Msg)) {
  let generation = model.site_generation + 1
  #(
    Model(
      ..model,
      site_generation: generation,
      site_socket: None,
      site_ws_started: True,
    ),
    ws.init("/ws", WebSocketMsg(generation, _)),
  )
}

fn game_page(uri: Uri) -> game.Model {
  case routes.from_uri(uri) {
    routes.GameRoom(id, _, replay) -> game.init_at(id, uri.fragment, replay)
    _ -> game.init("", None)
  }
}

fn clear_profile(model: Model) -> Model {
  Model(
    ..model,
    profile_user: NotInitialized,
    profile_notifications: alerts.Loading,
    profile_form: user.empty_fields,
    profile_form_unlisted: False,
    profile_form_old_password: "",
    profile_form_new_password: "",
    profile_form_confirm_password: "",
    profile_save: Ready,
    password_save: Ready,
  )
}

// Navigation and session restoration can finish in either order.
fn can_manage_notifications(model: Model) -> Bool {
  session.permission_any(model.session, ["profile.read"])
  && session.permission_any(model.session, ["profile.edit"])
}

fn load_profile(model: Model) -> #(Model, Effect(Msg)) {
  case model.route {
    routes.Profile -> {
      let #(profile, fetch) =
        user.load_profile(
          model.profile_user,
          model.session,
          model.base_uri,
          ProfileMeGot,
        )
      let next = Model(..model, profile_user: profile)
      case
        model.profile_user,
        session.subject(model.session),
        can_manage_notifications(model)
      {
        NotInitialized, Some(id), True -> {
          let #(next, settings) =
            update(next, ProfileNotifications(id, alerts.Load))
          #(next, effect.batch([fetch, settings]))
        }
        _, _, _ -> #(next, fetch)
      }
    }
    _ -> #(model, effect.none())
  }
}

fn load_access(model: Model) -> #(Model, Effect(Msg)) {
  case model.route {
    routes.Access(tab) -> {
      let screen = access.select_tab(model.access, routes.access_key(tab))
      let #(screen, fetch) = access.load(screen, model.session)
      #(Model(..model, access: screen), effect.map(fetch, AccessMsg))
    }
    _ -> #(model, effect.none())
  }
}

fn clear_user_forms(model: Model) -> Model {
  clear_profile(
    Model(
      ..model,
      access: access.clear(model.access),
      drafts: dict.new(),
      chat_join: "",
      inbox: chat.init(""),
      chat: chat.init(""),
      article_edits: dict.new(),
      short_url_form_target_url: "",
      short_url_form_short_code: "",
      short_url_save: Ready,
      tools: tools.empty(model.tools.generation + 1),
      notification_form_message: "",
      notification_sending: False,
      expanded_urls: set.new(),
      copy_feedback: None,
      delete_confirmation: None,
      game: game.clear_session(model.game),
    ),
  )
}

// Queue a deep link until the first authorized room snapshot arrives.
fn init_chat(room: String, route: Route) -> chat.Model {
  chat.Model(
    ..chat.init(room),
    locate: option.unwrap(routes.message_target(route), ""),
  )
}

// Join chat only after an authorized board snapshot. The watch link may
// still be in flight when the game route first opens.
fn game_chat(model: Model) -> #(Model, Effect(Msg)) {
  let room = "game-" <> model.game.id
  let allowed = case model.session {
    session.Unauthenticated -> True
    session.Authenticated(_) -> session.permission_any(model.session, ["chat.read"])
    session.Pending -> False
  }
  case model.route, model.game.room, allowed, model.chat.room == room {
    routes.GameRoom(..), Some(_), True, False -> #(
      Model(..model, chat: init_chat(room, model.route)),
      effect.map(chat.start(room), fn(msg) {
        SessionBound(model.session_generation, ChatMsg(msg))
      }),
    )
    routes.GameRoom(..), None, _, True -> #(
      Model(..model, chat: chat.init("")),
      effect.map(chat.stop(), ChatMsg),
    )
    _, _, _, _ -> #(model, effect.none())
  }
}

fn navigate_chat(model: Model, changed_identity: Bool) -> #(Model, Effect(Msg)) {
  let current = model.chat
  let drafts = case changed_identity, current.room {
    True, _ -> dict.new()
    _, "" -> model.drafts
    _, id ->
      case
        string.starts_with(id, "game-")
        || current.status == chat.Denied
        || { current.draft == "" && current.reply_to == "" && current.outbox == [] }
      {
        True -> dict.delete(model.drafts, id)
        False -> dict.insert(model.drafts, id, chat.save_draft(current))
      }
  }
  let model = Model(..model, drafts:)
  let target = case model.route {
    routes.ChatRoom(id, _) -> Some(id)
    _ -> None
  }
  case target, model.session {
    None, _ | _, session.Pending -> #(
      Model(..model, chat: chat.init("")),
      effect.map(chat.stop(), ChatMsg),
    )
    Some(_), session.Unauthenticated if model.chat_join != "" -> #(
      Model(..model, chat: chat.init("")),
      effect.map(chat.stop(), ChatMsg),
    )
    Some(id), _ -> {
      let next = case !changed_identity && model.chat.room == id {
        True -> model.chat
        False ->
          case dict.get(drafts, id) {
            Ok(draft) ->
              chat.Model(
                ..init_chat(id, model.route),
                draft: draft.text,
                reply_to: draft.target,
                outbox: draft.outbox,
              )
            Error(_) -> init_chat(id, model.route)
          }
      }
      #(
        Model(..model, chat: next, drafts: dict.delete(drafts, id)),
        effect.map(chat.open_room(id, model.chat_join), fn(msg) {
          SessionBound(model.session_generation, ChatMsg(msg))
        }),
      )
    }
  }
}

fn session_changed(model: Model, auth: Session) -> #(Model, Effect(Msg)) {
  let #(next, effects) = set_session(model, auth)
  #(next, effect.batch([effects, session.notify_change()]))
}

// URLs replay a complete snapshot on every connection, without a cursor.
fn reset_urls(
  kv: sync.KV(String, short_url.ShortUrl),
) -> sync.KV(String, short_url.ShortUrl) {
  sync.KV(..kv, state: sync.NotInitialized, data: dict.new(), revision: 0)
}

fn set_session(model: Model, auth: Session) -> #(Model, Effect(Msg)) {
  let identity_changed =
    session.subject(model.session) != session.subject(auth)
    || session.permissions(model.session) != session.permissions(auth)
    || session.wide(model.session) != session.wide(auth)
  let clear = case identity_changed && model.session != session.Pending {
    True -> effect.map(chat.forget_drafts(), ChatMsg)
    False -> effect.none()
  }
  let model = case identity_changed {
    False -> model
    True ->
      case model.session {
        session.Pending -> clear_profile(model)
        _ -> clear_user_forms(model)
      }
  }
  let room = game.Model(..model.game, auth:)
  let reconnect = case model.route, model.session == auth {
    routes.GameRoom(..), False -> effect.map(game.start(room), GameMsg)
    _, _ -> effect.none()
  }
  let #(model, fetch) = load_profile(Model(..model, session: auth, game: room))
  let #(model, directory) = load_access(model)
  #(model, effect.batch([fetch, directory, reconnect, clear]))
}

// Bind sockets only after the session generation has advanced.
fn sync_chat(model: Model) -> #(Model, Effect(Msg)) {
  let allowed =
    model.session == session.Unauthenticated
    || session.permission_any(model.session, ["chat.read"])
  let base = chat.init("")
  case allowed {
    False -> {
      let empty = case model.session {
        session.Pending -> base
        _ -> chat.Model(..base, status: chat.Denied)
      }
      #(
        Model(..model, inbox: empty, chat: empty, drafts: dict.new()),
        effect.map(chat.disconnect(), ChatMsg),
      )
    }
    True -> {
      let #(next, room) = navigate_chat(Model(..model, inbox: base), True)
      let inbox =
        effect.map(chat.start(""), fn(msg) {
          SessionBound(model.session_generation, InboxMsg(msg))
        })
      #(next, effect.batch([room, inbox]))
    }
  }
}

fn update_navigation(model: Model, uri: Uri) -> #(Model, Effect(Msg)) {
  let route = routes.from_uri(uri)
  let model = case model.route == route {
    True -> model
    False -> Model(..model, tools: tools.empty(model.tools.generation + 1))
  }
  let model = case model.route, route {
    routes.Access(_), routes.Access(_) -> model
    routes.Access(_), _ | routes.Join, _ ->
      Model(..model, access: access.clear(model.access))
    routes.Notifications(_), routes.Notifications(_) -> model
    routes.Notifications(_), _ ->
      Model(
        ..model,
        notification_form_message: "",
        inbox: chat.Model(..model.inbox, draft: "", pending: "", error: ""),
      )
    routes.Chat, routes.Chat -> model
    routes.Chat, _ ->
      Model(
        ..model,
        inbox: chat.Model(
          ..chat.reset_picker(model.inbox),
          pending: "",
          error: "",
        ),
      )
    routes.Profile, routes.Profile -> model
    routes.Profile, _ -> clear_profile(model)
    routes.UiComponents(_), routes.UiComponents(_) -> model
    routes.UiComponents(_), _ -> Model(..model, samples: initial_samples())
    _, _ -> model
  }
  let model = case route {
    routes.Dashboard(query) | routes.Debug(query) ->
      Model(..model, dashboard_initial: query)
    routes.UiComponents(tab) -> {
      let samples = model.samples
      let preview = case tab {
        routes.ChatExample -> chat.mark_read(samples.preview)
        _ -> samples.preview
      }
      Model(..model, samples: Samples(..samples, preview:, copied: False))
    }
    _ -> Model(..model, dashboard_initial: None)
  }
  let chat_join = case route, uri.fragment {
    routes.ChatRoom(..), Some("join=" <> token) -> token
    _, _ -> ""
  }
  let model =
    Model(..model, chat_join:, profile_menu_open: False, notice: Ready)
  case route {
    routes.Grid -> {
      let #(room, fx) = live_grid.enter(model.grid)
      #(Model(..model, route:, grid: room), effect.map(fx, GridMsg))
    }
    routes.Access(_) -> load_access(Model(..model, route:))
    routes.Join -> {
      let #(screen, strip) = access.invitation(model.access, uri.fragment)
      #(Model(..model, route:, access: screen), effect.map(strip, AccessMsg))
    }
    routes.Profile -> {
      let model = Model(..model, route:)
      case model.profile_user {
        Errored(_, _) -> load_profile(clear_profile(model))
        _ -> load_profile(model)
      }
    }
    _ -> #(Model(..model, route:), effect.none())
  }
}

// VIEW ------------------------------------------------------------------------

fn view(model: Model) -> Element(Msg) {
  let page =
    page.from_route(
      loading: False,
      route: model.route,
      session: model.session,
      articles: model.article_kv,
      kv_url: model.short_url_kv,
    )
  case page, session.permission_any(model.session, ["phos.view"]) {
    page.PageGrid, _
      if model.grid.phase == live_grid.Live || model.grid.phase == live_grid.Local
    -> html.main([
      mouse.navigation("mousedown", Navigate),
      mouse.navigation("click", Navigate),
      attr.class("fixed inset-0 h-dvh bg-zinc-900 text-zinc-100"),
    ], [element.map(live_grid_page.view(model.grid), GridMsg)])
    page.PageDashboard(_), True ->
      html.main([attr.class("fixed inset-0")], [
        page_debug.phos_frame(model.session, model.dashboard_initial),
      ])
    _, _ -> view_site(page, model)
  }
}

fn view_site(page: page.Page, model: Model) -> Element(Msg) {
  let content = [save_feedback(model.notice), ..page_content(page, model)]
  let conversation = case page {
    page.PageChatRoom(_) -> chat_room.active(model.chat)
    _ -> False
  }
  // The board and trace waterfall use the available width on large screens.
  let layout = case page {
    page.PageGrid -> "grid-page py-4"
    page.PageHnefatafl(..) -> "game-page py-4"
    page.PageDebug(_) -> page_debug.layout(model.session)
    _ -> "max-w-screen-md py-6 sm:py-8 md:py-10"
  }
  html.div(
    [
      mouse.navigation("mousedown", Navigate),
      mouse.navigation("click", Navigate),
      attr.class(
        "flex flex-col bg-zinc-900 text-zinc-100 selection:bg-pink-700 selection:text-zinc-100 "
        <> case conversation {
          True -> "h-dvh overflow-hidden"
          False -> "min-h-dvh"
        },
      ),
    ],
    [
      view_header(model, conversation),
      html.main(
        [
          attr.class(case conversation {
            True ->
              "mx-auto w-full max-w-screen-md flex-1 min-h-0 flex flex-col px-2 sm:px-6 md:px-10 pt-1 pb-[max(0.375rem,env(safe-area-inset-bottom))]"
            False -> "mx-auto w-full flex-1 px-4 sm:px-6 md:px-10 " <> layout
          }),
        ],
        content,
      ),
      // The full-height conversation keeps its composer at the viewport edge.
      case conversation {
        True -> element.none()
        False ->
          html.footer([attr.class("shrink-0 border-t border-zinc-800")], [
            html.div(
              [
                attr.class(
                  "mx-auto max-w-screen-md px-4 pt-4 pb-[max(1rem,env(safe-area-inset-bottom))] sm:px-6 md:px-10",
                ),
              ],
              [ui.release_details(model.build, model.deploy_version)],
            ),
          ])
      },
      view_modals(model),
    ],
  )
}

fn page_content(page: page.Page, model: Model) -> List(Element(Msg)) {
  case page {
    page.Loading(_) -> view_loading()
    page.PageAccess(_) | page.PageJoin ->
      access.view(model.access, model.session)
      |> list.map(element.map(_, AccessMsg))
    page.PageIndex -> index.view()
    page.PageGames -> [
      hnefatafl.games(model.game, model.lobby, LoginFormToggled, LobbyMsg),
      case game.can_open(model.game) && game.can_host(model.game) {
        True -> element.map(hnefatafl.new_game(), GameMsg)
        False -> element.none()
      },
      element.map(ui.game_card(grid_page.feature()), fn(action) {
        GridMsg(live_grid.Action(action))
      }),
    ]
    page.PageGrid -> [element.map(live_grid_page.view(model.grid), GridMsg)]
    page.PageHnefatafl(id, tab) ->
      case model.session {
        session.Pending -> view_loading()
        _ -> [
          hnefatafl.view(
            model.game,
            tab,
            GameMsg,
            case model.chat.room == "game-" <> id {
              True -> Some(element.map(chat_room.game(model.chat), ChatMsg))
              False -> None
            },
            model.chat.unread,
          ),
          case game.valid_room(id) {
            False -> element.none()
            True ->
              element.map(
                tools.game(model.tools, model.session, id, case model.game.room {
                  Some(r) -> r.role != "spectator"
                  None -> False
                }),
                ToolMsg,
              )
          },
        ]
      }
    page.PageArticleList(_, _, session) ->
      article_list.view(
        model.article_kv,
        session,
        ArticleCreateClicked,
        element.map(
          tools.owner_field(model.tools, session, "article.create"),
          ToolMsg,
        ),
      )
    page.PageArticle(article, session) ->
      case article_feed.loaded(model.article_feed, article) {
        False -> view_loading()
        True ->
          view_article.view_article_page(
            article,
            session,
            ArticlePublishClicked,
            ArticleUnpublishClicked,
            ArticleDeleteClicked,
            ArticleDeleteConfirmClicked,
            fn() { ArticleDeleteCancelClicked },
            model.delete_confirmation,
          )
      }
    page.PageArticleEdit(article, _) ->
      case
        article.can_edit(article, model.session),
        article_feed.loaded(model.article_feed, article)
      {
        True, False -> view_loading()
        True, True -> view_article_edit(model, editing(model, article))
        False, _ -> [
          ui.error_state(
            ui.ErrorPermission,
            "Editing unavailable",
            "You do not have permission to edit this article.",
            None,
          ),
        ]
      }
    page.PageError(error) -> {
      case error {
        page.ArticleNotFound(_, _) | page.ArticleEditNotFound(_) ->
          view_article.view_article_not_found()
        page.HttpError(error, _) -> [view_error(error_string.http_error(error))]
        page.AuthenticationRequired(_, action) -> [
          ui.sign_in_required(action, LoginFormToggled),
        ]
        page.Other(msg) -> [view_error(msg)]
      }
    }
    page.PageAbout -> about.view()
    page.PageUrlShortIndex(kv_url) ->
      case model.session {
        session.Pending -> view_loading()
        session.Unauthenticated -> [
          ui.sign_in_required(
            "create and manage short links here",
            LoginFormToggled,
          ),
        ]
        _ ->
          url_index.view(
            kv_url:,
            create_form: view_url_form(model),
            callbacks: url_actions(model),
            expanded_urls: model.expanded_urls,
            delete_confirmation: model.delete_confirmation,
            copy_feedback: model.copy_feedback,
          )
      }
    page.PageUrlShortInfo(short, _) ->
      url_list.details(
        short,
        url_actions(model),
        model.copy_feedback,
        model.delete_confirmation,
      )
      |> list.append([
        case model.short_url_kv.state {
          sync.InSync ->
            element.map(
              tools.destination(model.tools, model.session, short),
              ToolMsg,
            )
          _ -> element.none()
        },
      ])
    page.PageDjotDemo(_) -> view_djot_demo(model.djot_demo_content)
    page.PageUiComponents(tab) -> view_ui_components(model.samples, tab)
    page.PageChatIndex ->
      list.append(
        chat_index.view(model.inbox) |> list.map(element.map(_, InboxMsg)),
        [element.map(tools.moderation(model.tools, model.session), ToolMsg)],
      )
    page.PageChatRoom(_)
      if model.chat_join != "" && model.session == session.Unauthenticated
    -> [ui.sign_in_required("join this guest chat", LoginFormToggled)]
    page.PageChatRoom(_) ->
      list.append(
        chat_room.view(model.chat) |> list.map(element.map(_, ChatMsg)),
        [element.map(tools.feedback(model.tools), ToolMsg)],
      )
    page.PageNotifications(tab) -> view_notifications(model, tab)
    page.PageProfile(_) -> view_profile(model)
    page.PageDashboard(_) -> [
      page_debug.phos_frame(model.session, model.dashboard_initial),
    ]
    page.PageDebug(query) ->
      page_debug.view(
        model.session,
        model.dashboard_initial,
        query,
        model.article_kv,
        model.short_url_kv,
        model.sub_time,
      )
    page.PageNotFound(uri) -> view_not_found(uri)
  }
}

// PROFILE VIEW -----------------------------------------------------------------
fn edited(status: SaveStatus) -> SaveStatus {
  case status {
    Saving -> Saving
    _ -> Ready
  }
}

fn save_feedback(status: SaveStatus) -> Element(Msg) {
  case status {
    Ready | Saving -> element.none()
    Saved(message) ->
      html.div([attr.role("status")], [
        ui.notice(message, ui.ColorGreen, False, None),
      ])
    SaveFailed(message) ->
      html.div([attr.role("alert")], [
        ui.notice(message, ui.ColorRed, False, None),
      ])
  }
}

fn profile_save_state(model: Model) -> ui.ButtonState {
  case
    model.profile_user,
    model.profile_save,
    session.permission_any(model.session, ["profile.edit"])
  {
    _, Saving, _ -> ui.ButtonStatePending
    Loaded(profile, _, _), _, True
      if { model.profile_form.username != "" || profile.fields.username == "" }
      && {
        profile.fields != model.profile_form
        || profile.unlisted != model.profile_form_unlisted
      }
    -> ui.ButtonStateNormal
    _, _, _ -> ui.ButtonStateDisabled
  }
}

fn password_save_state(model: Model) -> ui.ButtonState {
  let valid = password.problem(model.profile_form_new_password) == None
  case
    model.password_save,
    session.permission_any(model.session, ["profile.password"])
  {
    Saving, _ -> ui.ButtonStatePending
    _, True
      if valid
      && model.profile_form_old_password != ""
      && model.profile_form_new_password == model.profile_form_confirm_password
    -> ui.ButtonStateNormal
    _, _ -> ui.ButtonStateDisabled
  }
}

fn view_profile(model: Model) -> List(Element(Msg)) {
  let header =
    ui.page_header(
      "Your Profile",
      case
        session.permission_any(model.session, ["profile.edit"]),
        session.permission_any(model.session, ["profile.password"])
      {
        True, True ->
          Some("Update your personal information and change password")
        True, False -> Some("Update your personal information")
        False, True -> Some("Change your password")
        False, False -> None
      },
    )
  let content = case model.profile_user {
    NotInitialized -> [
      ui.error_state(
        ui.ErrorPermission,
        "Profile unavailable",
        "Your role has no profile permissions.",
        None,
      ),
    ]
    Pending(_, _) -> [ui.loading_state("Loading profile", None, ui.ColorTeal)]
    Errored(_, _) -> [
      ui.error_state(
        ui.ErrorGeneric,
        "Failed to load profile",
        "Please try again",
        Some(RetryProfile),
      ),
    ]
    Loaded(profile, _, _) -> [
      case session.permission_any(model.session, ["profile.edit"]) {
        False ->
          case session.permission_any(model.session, ["profile.read"]) {
            True ->
              ui.card_with_title("profile", "Profile Information", [
                ui.help_text("Username · " <> profile.fields.username),
                element.fragment(profile_fields.summary(profile.fields)),
                profile_visibility(model, False),
              ])
            False -> element.none()
          }
        True -> view_profile_fields(model)
      },
      case session.permission_any(model.session, ["profile.password"]) {
        True -> view_password_fields(model)
        False -> element.none()
      },
      element.map(tools.inbox(model.tools, model.session), ToolMsg),
      case can_manage_notifications(model) {
        True ->
          element.map(
            alerts.view(model.profile_notifications),
            ProfileNotifications(profile.id, _),
          )
        False -> element.none()
      },
    ]
  }
  [header, ..content]
}

fn profile_visibility(model: Model, editable: Bool) -> Element(Msg) {
  html.div([], [
    ui.form_checkbox(
      "Show my username in chat and game invitation lists",
      "public",
      editable && model.profile_save != Saving,
      !model.profile_form_unlisted,
      ProfilePublicChanged,
    ),
    ui.help_text(
      "Turning this off keeps existing chats, games and shared links working.",
    ),
  ])
}

fn view_profile_fields(model: Model) -> Element(Msg) {
  let can_read = session.permission_any(model.session, ["profile.read"])
  ui.card("profile", [
    html.h3([attr.class("text-lg text-pink-700 font-light mb-4")], [
      html.text("Profile Information"),
    ]),
    ui.action_form(ProfileSaveClicked, [
      html.fieldset(
        [
          attr.class("space-y-4 max-w-xl min-w-0"),
          attr.disabled(model.profile_save == Saving),
        ],
        [
          profile_fields.username(
            model.profile_form.username,
            can_read,
            ProfileEdited,
          ),
          profile_fields.optional(model.profile_form, ProfileEdited),
          case can_read {
            True -> profile_visibility(model, True)
            False -> element.none()
          },
          ui.submit(
            case model.profile_save {
              Saving -> "Saving…"
              _ -> "Save Changes"
            },
            ui.ColorTeal,
            profile_save_state(model),
          ),
          save_feedback(model.profile_save),
        ],
      ),
    ]),
  ])
}

fn view_password_fields(model: Model) -> Element(Msg) {
  ui.card("password", [
    html.h3([attr.class("text-lg text-pink-700 font-light mb-4")], [
      html.text("Change Password"),
    ]),
    html.div([attr.class("space-y-4 max-w-xl")], [
      ui.form_input(
        "Current Password",
        model.profile_form_old_password,
        "Current password",
        "password",
        True,
        None,
        ProfileFormOldPasswordUpdated,
      ),
      profile_fields.new_password(
        "New Password",
        model.profile_form_new_password,
        ProfileFormNewPasswordUpdated,
      ),
      ui.form_input(
        "Confirm Password",
        model.profile_form_confirm_password,
        "Confirm new password",
        "password",
        True,
        case
          model.profile_form_new_password,
          model.profile_form_confirm_password
        {
          "", _ -> None
          _, "" -> None
          new_pw, confirm_pw ->
            case new_pw == confirm_pw {
              True -> None
              False -> Some("Passwords do not match")
            }
        },
        ProfileFormConfirmPasswordUpdated,
      ),
      html.div([attr.class("flex gap-3")], [
        ui.button_on_click(
          case model.password_save {
            Saving -> "Changing…"
            _ -> "Change Password"
          },
          ui.ColorTeal,
          password_save_state(model),
          ProfileChangePasswordClicked,
        ),
      ]),
      save_feedback(model.password_save),
    ]),
  ])
}

fn view_modals(model: Model) -> Element(Msg) {
  case model.login_form_open {
    True -> view_login_modal(model)
    False -> element.none()
  }
}

fn login_button_state(model: Model) -> ui.ButtonState {
  ui.login_button_state(
    model.login_username,
    model.login_password,
    model.login_loading,
  )
}

fn view_login_modal(model: Model) -> Element(Msg) {
  ui.action_form(LoginFormSubmitted, [
    ui.modal_backdrop(LoginFormToggled),
    ui.modal(
      "Sign in",
      [
        ui.form_input_with_focus(
          "Username",
          model.login_username,
          "Enter your username",
          "text",
          True,
          None,
          LoginUsernameUpdated,
          Some("login-username-input"),
        ),
        ui.form_input(
          "Password",
          model.login_password,
          "Enter your password",
          "password",
          True,
          None,
          LoginPasswordUpdated,
        ),
        ui.login_failure_notice(model.login_failed),
      ],
      [
        ui.button_on_click(
          "Cancel",
          ui.ColorRed,
          ui.ButtonStateNormal,
          LoginFormToggled,
        ),
        ui.login_button(login_button_state(model)),
      ],
      LoginFormToggled,
    ),
  ])
}

// VIEW HEADER ----------------------------------------------------------------

fn view_logo() -> Element(Msg) {
  icon.view([attr.class("h-8 w-auto text-pink-700")], icon.Logo)
}

fn view_header(model: Model, conversation: Bool) -> Element(Msg) {
  let top_nav_attributes_small = [
    attr.class(
      "block w-full text-left px-4 py-2 text-sm text-zinc-400 hover:text-teal-300 hover:bg-teal-800/20 transition-colors cursor-pointer",
    ),
  ]
  html.nav(
    [
      attr.class(
        "sticky top-0 z-30 shrink-0 border-b bg-zinc-800 border-pink-700 font-mono "
        <> case conversation {
          True -> "py-1 md:pt-2 md:pb-0"
          False -> "py-2"
        },
      ),
    ],
    [
      html.div(
        [
          attr.class(
            "flex justify-between sm:px-6 md:px-10 items-center max-w-screen-md mx-auto "
            <> case conversation {
              True -> "px-2 md:flex-wrap"
              False -> "px-4"
            },
          ),
        ],
        [
          html.div([attr.classes([#("hidden md:block", conversation)])], [
            view_internal_link(routes.Index, [view_logo()]),
          ]),
          case conversation {
            True ->
              html.div(
                [
                  attr.class(
                    "flex-1 min-w-0 md:flex-none md:w-full md:order-last md:border-t md:border-zinc-700 md:mt-2",
                  ),
                ],
                [element.map(chat_room.header(model.chat, chat.attention(list.filter(model.inbox.rooms, fn(r) { r.id != model.chat.room }))), ChatMsg)],
              )
            False -> element.none()
          },
          html.div([attr.class("flex items-center gap-2")], [
            // Desktop navigation
            html.ul(
              [attr.class("hidden md:flex space-x-3 pr-2")],
              list.flatten([
                [
                  view_header_link(
                    target: routes.Articles,
                    current: model.route,
                    label: "Articles",
                    attributes: [],
                  ),
                  view_header_link(
                    target: routes.Games,
                    current: model.route,
                    label: "Games",
                    attributes: [],
                  ),
                  view_header_link(
                    target: routes.About,
                    current: model.route,
                    label: "About",
                    attributes: [],
                  ),
                  view_header_link(
                    target: routes.UrlShortIndex,
                    current: model.route,
                    label: "Short links",
                    attributes: [],
                  ),
                  view_header_link(
                    target: routes.Notifications(routes.ContactChat),
                    current: model.route,
                    label: "Contact",
                    attributes: [],
                  ),
                ],
                case model.session {
                  session.Authenticated(_) -> []
                  _ -> []
                },
              ]),
            ),
            html.div(
              [attr.role("status"), attr.attribute("aria-live", "polite")],
              [
                case chat.attention(model.inbox.rooms), conversation {
                  _, True -> element.none()
                  0, _ -> element.none()
                  count, _ ->
                    view_internal_link(routes.Chat, [
                      ui.status_badge(
                        "Chat · " <> int.to_string(count),
                        ui.ColorPink,
                      ),
                    ])
                },
              ],
            ),
            // Hamburger menu for auth actions
            html.div([attr.class("relative")], [
              html.button(
                [
                  attr.class(
                    "px-4 py-2 bg-zinc-800 hover:bg-teal-500/10 transition-colors duration-200",
                  ),
                  attr.attribute("aria-label", "Site menu"),
                  mouse.on_mouse_down_no_right(ProfileMenuToggled),
                  mouse.keyboard_click(ProfileMenuToggled),
                ],
                [
                  case model.profile_menu_open {
                    True -> icon.view([attr.class("w-6 h-6")], icon.Close)
                    False -> icon.view([attr.class("w-6 h-6")], icon.Menu)
                  },
                ],
              ),
              // Dropdown menu
              case model.profile_menu_open {
                True ->
                  html.div(
                    [
                      attr.class(
                        "absolute right-0 mt-2 w-48 max-h-[calc(100dvh-4rem)] overflow-y-auto overscroll-contain shadow-lg bg-zinc-800 border border-l-2 border-zinc-700 z-50",
                      ),
                    ],
                    [
                      html.div([attr.class("py-1")], [
                        // mobile nav
                        case conversation {
                          True ->
                            html.div([attr.class("md:hidden")], [
                              ui.menu_link(
                                "Home",
                                ui.ColorNeutral,
                                routes.Index,
                              ),
                            ])
                          False -> element.none()
                        },
                        html.ul(
                          [
                            attr.class(
                              "flex md:hidden flex-col border-b border-zinc-400",
                            ),
                          ],
                          [
                            view_header_link(
                              target: routes.Articles,
                              current: model.route,
                              label: "Articles",
                              attributes: top_nav_attributes_small,
                            ),
                            view_header_link(
                              target: routes.Games,
                              current: model.route,
                              label: "Games",
                              attributes: top_nav_attributes_small,
                            ),
                            view_header_link(
                              target: routes.About,
                              current: model.route,
                              label: "About",
                              attributes: top_nav_attributes_small,
                            ),
                            view_header_link(
                              target: routes.UrlShortIndex,
                              current: model.route,
                              label: "Short links",
                              attributes: top_nav_attributes_small,
                            ),
                            view_header_link(
                              target: routes.Notifications(routes.ContactChat),
                              current: model.route,
                              label: "Contact",
                              attributes: top_nav_attributes_small,
                            ),
                          ],
                        ),
                        html.ul(
                          [],
                          list.flatten([
                            [
                              view_header_link(
                                target: routes.UiComponents(routes.Private),
                                current: model.route,
                                label: "UI",
                                attributes: top_nav_attributes_small,
                              ),
                              view_header_link(
                                target: routes.Debug(None),
                                current: model.route,
                                label: "Debug",
                                attributes: top_nav_attributes_small,
                              ),
                            ],
                            case access.can_open(model.session) {
                              True -> [
                                html.li([], [
                                  ui.menu_link(
                                    "Users & roles",
                                    ui.ColorTeal,
                                    routes.Access(routes.People),
                                  ),
                                ]),
                              ]
                              False -> []
                            },
                            case model.session {
                              session.Unauthenticated -> [
                                view_header_link(
                                  routes.Chat,
                                  model.route,
                                  "Chat",
                                  top_nav_attributes_small,
                                ),
                                html.li([], [
                                  ui.button_menu(
                                    "Sign in",
                                    ui.ColorTeal,
                                    ui.ButtonStateNormal,
                                    ProfileMenuAction(LoginFormToggled),
                                  ),
                                ]),
                              ]
                              session.Pending -> [
                                html.li([], [
                                  ui.button_menu(
                                    "Sign in",
                                    ui.ColorTeal,
                                    ui.ButtonStatePending,
                                    ProfileMenuAction(AuthLogoutClicked),
                                  ),
                                ]),
                              ]
                              session.Authenticated(_auth_sess) -> [
                                view_header_link(
                                  target: routes.Chat,
                                  current: model.route,
                                  label: "Chat",
                                  attributes: top_nav_attributes_small,
                                ),
                                html.li([], [
                                  case
                                    session.permission_any(model.session, [
                                      "profile.read", "profile.edit",
                                      "profile.password",
                                    ])
                                  {
                                    False -> element.none()
                                    True ->
                                      ui.menu_link(
                                        "Profile",
                                        ui.ColorTeal,
                                        routes.Profile,
                                      )
                                  },
                                  ui.button_menu(
                                    "Sign out",
                                    ui.ColorOrange,
                                    ui.ButtonStateNormal,
                                    ProfileMenuAction(AuthLogoutClicked),
                                  ),
                                ]),
                              ]
                            },
                          ]),
                        ),
                      ]),
                    ],
                  )
                False -> html.div([], [])
              },
            ]),
          ]),
        ],
      ),
    ],
  )
}

fn view_header_link(
  target to: Route,
  current curr: Route,
  label text: String,
  attributes extra_attr: List(Attribute(Msg)),
) -> Element(Msg) {
  html.li(
    list.append(extra_attr, [
      attr.classes([
        #(
          "relative cursor-pointer transition-all duration-300 ease-out px-3 py-2 rounded-lg",
          True,
        ),
        #("active text-pink-500", routes.is_sub(route: to, maybe_sub: curr)),
      ]),
      attr.attribute("data-route", routes.to_string(to)),
    ]),
    [view_internal_link(to, [html.text(text)])],
  )
}

fn view_loading() -> List(Element(Msg)) {
  [ui.loading_state("Loading page...", None, ui.ColorNeutral)]
}

fn view_article_edit(model: Model, article: Article) -> List(Element(Msg)) {
  case article.draft {
    None -> [view_error("no draft..")]
    Some(draft) -> {
      let preview_content = case article.draft_content(draft) {
        "" -> "Start typing in the editor to see the preview here..."
        content -> content
      }
      let draft_article =
        article.ArticleV1(
          author: article.author,
          owner: article.owner,
          published_at: article.published_at,
          tags: article.tags,
          title: article.draft_title(draft),
          content: preview_content,
          draft: None,
          id: article.id,
          leading: article.draft_leading(draft),
          revision: article.revision,
          slug: article.draft_slug(draft),
          subtitle: article.draft_subtitle(draft),
        )
      let preview =
        view_article.view_article_page(
          draft_article,
          session.Unauthenticated,
          fn(_article) { NoOp },
          fn(_article) { NoOp },
          fn(_article) { NoOp },
          fn(_article) { NoOp },
          fn() { NoOp },
          None,
        )

      [
        // Toggle button for mobile
        html.div([attr.class("lg:hidden mb-4 flex justify-center")], [
          ui.button(
            case model.edit_view_mode {
              EditViewModeEdit -> "Show Preview"
              EditViewModePreview -> "Show Editor"
            },
            ui.ColorTeal,
            ui.ButtonStateNormal,
            EditViewModeToggled,
          ),
        ]),
        // Main content area
        html.div(
          [
            attr.classes([
              #("grid gap-4 lg:gap-8 h-screen", True),
              #("grid-cols-1 lg:grid-cols-2", True),
            ]),
          ],
          [
            // Editor column
            html.div(
              [
                attr.classes([
                  #("space-y-4", True),
                  #("lg:block", True),
                  #("lg:col-span-1", True),
                  #("col-span-2", model.edit_view_mode == EditViewModeEdit),
                  #("hidden", model.edit_view_mode == EditViewModePreview),
                ]),
              ],
              view_edit_actions(draft, article),
            ),
            // Preview column
            html.div(
              [
                attr.classes([
                  #("max-w-screen-md mx-auto px-10 py-10 overflow-y-auto", True),
                  #("lg:block", True),
                  #("lg:col-span-1", True),
                  #("col-span-2", model.edit_view_mode == EditViewModePreview),
                  #("hidden", model.edit_view_mode == EditViewModeEdit),
                ]),
              ],
              preview,
            ),
          ],
        ),
        view_djot_quick_reference(),
      ]
    }
  }
}

fn view_edit_actions(
  draft: article.Draft,
  article: Article,
) -> List(Element(Msg)) {
  [
    // Form inputs - Slug with revision
    html.div([attr.class("mb-4")], [
      html.div([attr.class("flex items-center justify-between mb-1")], [
        html.label([attr.class("block text-sm font-medium text-zinc-400")], [
          html.text("Slug"),
        ]),
        html.span([attr.class("text-xs text-zinc-500")], [
          html.text("rev " <> int.to_string(article.revision)),
        ]),
      ]),
      html.input([
        attr.class(
          "w-full bg-zinc-800 border border-zinc-600 rounded-md p-3 sm:p-2 font-light text-zinc-100 focus:border-pink-700 focus:ring-1 focus:ring-pink-700 focus:outline-none transition-colors duration-200",
        ),
        attr.value(article.draft_slug(draft)),
        attr.id("edit-" <> article.slug <> "-" <> "Slug"),
        event.on_input(fn(value) {
          ArticleDraftChanged(article.id, article.draft_set_slug(_, value))
        }),
      ]),
    ]),
    view_article_edit_input(
      "Title",
      ArticleEditInputTypeTitle,
      article.draft_title(draft),
      fn(value) {
        ArticleDraftChanged(article.id, article.draft_set_title(_, value))
      },
      article.slug,
    ),
    view_article_edit_input(
      "Subtitle",
      ArticleEditInputTypeSubtitle,
      article.draft_subtitle(draft),
      fn(value) {
        ArticleDraftChanged(article.id, article.draft_set_subtitle(_, value))
      },
      article.slug,
    ),
    // Leading as textarea
    html.div([attr.class("mb-4")], [
      html.label([attr.class("block text-sm font-medium text-zinc-400 mb-1")], [
        html.text("Introduction"),
      ]),
      html.textarea(
        [
          attr.class(
            "w-full h-20 sm:h-24 bg-zinc-800 border border-zinc-600 rounded-md p-3 sm:p-2 font-bold text-zinc-100 resize-none focus:border-pink-700 focus:ring-1 focus:ring-pink-700 focus:outline-none transition-colors duration-200",
          ),
          attr.value(article.draft_leading(draft)),
          attr.id("edit-" <> article.slug <> "-" <> "Leading"),
          event.on_input(fn(value) {
            ArticleDraftChanged(article.id, article.draft_set_leading(_, value))
          }),
          attr.placeholder("Write an introduction…"),
        ],
        article.draft_leading(draft),
      ),
      ui.help_text(
        "This appears in the article list and at the top of your post.",
      ),
    ]),
    // Content editor
    html.div([attr.class("mb-4")], [
      html.label([attr.class("block text-sm font-medium text-zinc-400 mb-1")], [
        html.text("Content"),
      ]),
      html.textarea(
        [
          attr.class(
            "w-full h-64 sm:h-80 lg:h-96 bg-zinc-800 border border-zinc-600 rounded-md p-4 font-mono text-sm text-zinc-100 resize-none focus:border-pink-700 focus:ring-1 focus:ring-pink-700 focus:outline-none transition-colors duration-200",
          ),
          attr.value(article.draft_content(draft)),
          event.on_input(fn(value) {
            ArticleDraftChanged(article.id, article.draft_set_content(_, value))
          }),
          attr.placeholder("Write your article content in Djot format..."),
        ],
        article.draft_content(draft),
      ),
    ]),
    // Draft actions
    html.div([attr.class("flex justify-end gap-4")], [
      html.button(
        [
          attr.class(
            "px-4 py-2 bg-zinc-700 text-zinc-300 rounded-md hover:bg-zinc-600 transition-colors duration-200",
          ),
          mouse.on_mouse_down_no_right(ArticleDraftDiscardClicked(article.id)),
          attr.disabled(article.draft_is_saving(draft)),
        ],
        [html.text("Discard Changes")],
      ),
      html.button(
        [
          attr.class(
            "px-4 py-2 bg-teal-700 text-white rounded-md hover:bg-teal-600 transition-colors duration-200",
          ),
          mouse.on_mouse_down_no_right(ArticleDraftSaveClicked(article.id)),
          attr.disabled(article.draft_is_saving(draft)),
        ],
        [
          case article.draft_is_saving(draft) {
            True -> html.text("Saving...")
            False -> html.text("Save Article")
          },
        ],
      ),
    ]),
  ]
}

fn view_djot_quick_reference() -> Element(Msg) {
  // Quick reference section
  html.div(
    [attr.class("mt-8 p-4 bg-zinc-800 rounded-lg border border-zinc-700")],
    [
      html.h3([attr.class("text-lg text-pink-700 font-light")], [
        html.text("Djot Quick Reference"),
      ]),
      html.p([attr.class("text-zinc-300 mb-6")], [
        html.strong([], [html.text("Note: ")]),
        html.text("This editor uses Djot format. See the "),
        html.a(
          [
            attr.href(
              "https://htmlpreview.github.io/?https://github.com/jgm/djot/blob/master/doc/syntax.html",
            ),
            attr.class("text-zinc-300 underline"),
          ],
          [html.text("djot syntax documentation")],
        ),
        html.text(" for complete details."),
      ]),
      html.div(
        [
          attr.class(
            "grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-4 text-sm",
          ),
        ],
        [
          html.div([], [
            html.h4([attr.class("text-pink-700 font-medium mb-2")], [
              html.text("Headings"),
            ]),
            html.code([attr.class("text-zinc-300")], [
              html.pre([attr.class("text-zinc-300")], [
                html.text("# H1\n## H2\n### H3"),
              ]),
            ]),
          ]),
          html.div([], [
            html.h4([attr.class("text-pink-700 font-medium mb-2")], [
              html.text("Text"),
            ]),
            html.code([attr.class("text-zinc-300")], [
              html.pre([attr.class("text-zinc-300")], [
                html.text("_italic_\n*bold*\n`code`"),
              ]),
            ]),
          ]),
          html.div([], [
            html.h4([attr.class("text-pink-700 font-medium mb-2")], [
              html.text("Lists"),
            ]),
            html.code([attr.class("text-zinc-300")], [
              html.pre([attr.class("text-zinc-300")], [
                html.text("- item 1\n- item 2\n\n  - nested"),
              ]),
            ]),
          ]),
          html.div([], [
            html.h4([attr.class("text-pink-700 font-medium mb-2")], [
              html.text("Links"),
            ]),
            html.code([attr.class("text-zinc-300")], [
              html.pre([attr.class("text-zinc-300")], [
                html.text("[text](url)\n[text](url){title=\"tooltip\"}"),
              ]),
            ]),
          ]),
          html.div([], [
            html.h4([attr.class("text-pink-700 font-medium mb-2")], [
              html.text("Code Blocks"),
            ]),
            html.code([attr.class("text-zinc-300")], [
              html.pre([attr.class("text-zinc-300")], [
                html.text("```\ncode here\n```"),
              ]),
            ]),
          ]),
          html.div([], [
            html.h4([attr.class("text-pink-700 font-medium mb-2")], [
              html.text("Blockquotes"),
            ]),
            html.code([attr.class("text-zinc-300")], [
              html.pre([attr.class("text-zinc-300")], [
                html.text("> quoted text"),
              ]),
            ]),
          ]),
        ],
      ),
    ],
  )
}

type ArticleEditInputType {
  ArticleEditInputTypeSlug
  ArticleEditInputTypeTitle
  ArticleEditInputTypeSubtitle
  ArticleEditInputTypeLeading
}

fn view_article_edit_input(
  label: String,
  input_type: ArticleEditInputType,
  value: String,
  on_input: fn(String) -> Msg,
  article_slug: String,
) -> Element(Msg) {
  let label_classes = attr.class("block text-sm font-medium text-zinc-400 mb-1")
  let input_classes = case input_type {
    ArticleEditInputTypeSlug ->
      attr.class(
        "w-full bg-zinc-800 border border-zinc-600 rounded-md p-2 font-light text-zinc-100 focus:border-pink-700 focus:ring-1 focus:ring-pink-700 focus:outline-none transition-colors duration-200",
      )
    ArticleEditInputTypeTitle ->
      attr.class(
        "w-full bg-zinc-800 border border-zinc-600 rounded-md p-2 text-3xl text-pink-700 font-light focus:border-pink-700 focus:ring-1 focus:ring-pink-700 focus:outline-none transition-colors duration-200",
      )
    ArticleEditInputTypeSubtitle ->
      attr.class(
        "w-full bg-zinc-800 border border-zinc-600 rounded-md p-2 text-md text-zinc-500 font-light focus:border-pink-700 focus:ring-1 focus:ring-pink-700 focus:outline-none transition-colors duration-200",
      )
    ArticleEditInputTypeLeading ->
      attr.class(
        "w-full bg-zinc-800 border border-zinc-600 rounded-md p-2 font-bold text-zinc-100 focus:border-pink-700 focus:ring-1 focus:ring-pink-700 focus:outline-none transition-colors duration-200",
      )
  }
  html.div([attr.class("mb-4")], [
    html.label([label_classes], [html.text(label)]),
    html.input([
      input_classes,
      attr.value(value),
      attr.id("edit-" <> article_slug <> "-" <> label),
      event.on_input(on_input),
    ]),
  ])
}

fn view_url_form(model: Model) -> Element(Msg) {
  case session.permission_any(model.session, ["url.create"]) {
    True -> {
      let code = model.short_url_form_short_code
      let target = model.short_url_form_target_url
      let #(valid, error) = url_utils.validate_target_url(target)
      let state = case model.short_url_save, valid {
        Saving, _ -> ui.ButtonStatePending
        _, True -> ui.ButtonStateNormal
        _, False -> ui.ButtonStateDisabled
      }
      ui.card_with_title("create-url", "Create a short link", [
        ui.action_form(ShortUrlCreateClicked, [
          element.map(
            tools.owner_field(model.tools, model.session, "url.create"),
            ToolMsg,
          ),
          ui.form_input(
            "Target URL",
            target,
            "https://example.com",
            "url",
            True,
            case target {
              "" -> None
              _ -> error
            },
            ShortUrlFormTargetUrlUpdated,
          ),
          ui.form_input(
            "Short code (optional)",
            code,
            "Leave blank to generate one",
            "text",
            False,
            None,
            ShortUrlFormShortCodeUpdated,
          ),
          ui.help_text(
            "Enter notes for u.jst.dev/notes, or leave this blank to generate a code.",
          ),
          ui.submit("Create link", ui.ColorTeal, state),
        ]),
        case model.short_url_save {
          Saved(code) ->
            element.fragment([
              save_feedback(Saved("Short link created.")),
              ui.copy_field(
                "Short link",
                url_index.public_link(code),
                model.copy_feedback == Some(code),
                ShortUrlCopyClicked(code),
              ),
            ])
          status -> save_feedback(status)
        },
      ])
    }
    _ -> element.none()
  }
}

// legacy URL list view helpers removed

// legacy URL list view kept during refactor - now unused
fn view_compact_url_card(model: Model, url: ShortUrl) -> Element(Msg) {
  html.li(
    [
      attr.class(
        "bg-zinc-800 border border-zinc-700 rounded-lg transition-colors",
      ),
    ],
    [
      // Fixed header section that stays in place
      html.div([attr.class("flex items-center justify-between p-4")], [
        html.div([attr.class("flex items-center space-x-4 flex-1 min-w-0")], [
          // Short URL - clickable to copy
          html.button(
            [
              attr.class(
                "font-mono text-sm font-medium text-zinc-100 hover:text-pink-300 transition-colors cursor-pointer",
              ),
              mouse.on_mouse_down_no_right(ShortUrlCopyClicked(url.short_code)),
              attr.title("Click to copy short URL"),
            ],
            [
              html.span([attr.class("text-zinc-500")], [html.text("u.jst.dev/")]),
              html.span([attr.class("text-pink-400")], [
                html.text(url.short_code),
              ]),
              case model.copy_feedback == Some(url.short_code) {
                True ->
                  html.span([attr.class("ml-2 text-green-400 text-xs")], [
                    html.text("✓ Copied!"),
                  ])
                False -> element.none()
              },
            ],
          ),
          // Target URL (truncated) - clickable to expand
          html.div(
            [
              attr.class(
                "text-sm text-zinc-400 truncate flex-1 cursor-pointer hover:text-zinc-300 transition-colors",
              ),
              attr.title(url.target_url),
              mouse.on_mouse_down_no_right(ShortUrlToggleExpanded(url.id)),
            ],
            [
              html.span([attr.class("text-zinc-600")], [html.text("→ ")]),
              html.text(url.target_url),
            ],
          ),
          // Status badge - clickable to toggle active state
          html.button(
            [
              attr.class(case url.is_active {
                True ->
                  "inline-flex shrink-0 items-center rounded-full bg-green-600/20 px-2 py-1 text-xs font-medium text-green-400 ring-1 ring-inset ring-green-600/30 cursor-pointer hover:bg-green-600/30 transition-colors"
                False ->
                  "inline-flex shrink-0 items-center rounded-full bg-red-600/20 px-2 py-1 text-xs font-medium text-red-400 ring-1 ring-inset ring-red-600/30 cursor-pointer hover:bg-red-600/30 transition-colors"
              }),
              mouse.on_mouse_down_no_right(ShortUrlToggleActiveClicked(
                url.id,
                url.is_active,
              )),
              attr.title("Toggle active/inactive"),
            ],
            [
              html.text(case url.is_active {
                True -> "Active"
                False -> "Inactive"
              }),
            ],
          ),
          // Access count - clickable to expand
          html.div(
            [
              attr.class(
                "text-xs text-zinc-500 shrink-0 cursor-pointer hover:text-zinc-400 transition-colors",
              ),
              mouse.on_mouse_down_no_right(ShortUrlToggleExpanded(url.id)),
            ],
            [html.text(int.to_string(url.access_count) <> " clicks")],
          ),
        ]),
        // Expand indicator - clickable to expand
        html.div(
          [
            attr.class(
              "flex items-center space-x-2 ml-4 cursor-pointer hover:text-zinc-300 transition-colors",
            ),
            mouse.on_mouse_down_no_right(ShortUrlToggleExpanded(url.id)),
          ],
          [html.div([attr.class("text-zinc-500 text-sm")], [html.text("▼")])],
        ),
      ]),
    ],
  )
}

// legacy URL list view kept during refactor - now unused
fn view_expanded_url_card(model: Model, url: ShortUrl) -> Element(Msg) {
  html.li(
    [
      attr.class(
        "bg-zinc-800 border border-zinc-700 rounded-lg transition-colors",
      ),
    ],
    [
      // Fixed header section - identical to compact view
      html.div([attr.class("flex items-center justify-between p-4")], [
        html.div([attr.class("flex items-center space-x-4 flex-1 min-w-0")], [
          // Short URL - clickable to copy
          html.button(
            [
              attr.class(
                "font-mono text-sm font-medium text-zinc-100 hover:text-pink-300 transition-colors cursor-pointer",
              ),
              mouse.on_mouse_down_no_right(ShortUrlCopyClicked(url.short_code)),
              attr.title("Click to copy short URL"),
            ],
            [
              html.span([attr.class("text-zinc-500")], [html.text("u.jst.dev/")]),
              html.span([attr.class("text-pink-400")], [
                html.text(url.short_code),
              ]),
              case model.copy_feedback == Some(url.short_code) {
                True ->
                  html.span([attr.class("ml-2 text-green-400 text-xs")], [
                    html.text("✓ Copied!"),
                  ])
                False -> element.none()
              },
            ],
          ),
          // Target URL (truncated) - shows same as compact
          html.div(
            [
              attr.class("text-sm text-zinc-400 truncate flex-1"),
              attr.title(url.target_url),
            ],
            [
              html.span([attr.class("text-zinc-600")], [html.text("→ ")]),
              html.text(url.target_url),
            ],
          ),
          // Status badge - clickable to toggle active state
          html.button(
            [
              attr.class(case url.is_active {
                True ->
                  "inline-flex shrink-0 items-center rounded-full bg-green-600/20 px-2 py-1 text-xs font-medium text-green-400 ring-1 ring-inset ring-green-600/30 cursor-pointer hover:bg-green-600/30 transition-colors"
                False ->
                  "inline-flex shrink-0 items-center rounded-full bg-red-600/20 px-2 py-1 text-xs font-medium text-red-400 ring-1 ring-inset ring-red-600/30 cursor-pointer hover:bg-red-600/30 transition-colors"
              }),
              mouse.on_mouse_down_no_right(ShortUrlToggleActiveClicked(
                url.id,
                url.is_active,
              )),
              attr.title("Toggle active/inactive"),
            ],
            [
              html.text(case url.is_active {
                True -> "Active"
                False -> "Inactive"
              }),
            ],
          ),
          // Access count - same as compact
          html.div([attr.class("text-xs text-zinc-500 shrink-0")], [
            html.text(int.to_string(url.access_count) <> " clicks"),
          ]),
        ]),
        // Collapse indicator
        html.div(
          [
            attr.class(
              "flex items-center space-x-2 ml-4 cursor-pointer hover:text-zinc-300 transition-colors",
            ),
            mouse.on_mouse_down_no_right(ShortUrlToggleExpanded(url.id)),
          ],
          [html.div([attr.class("text-zinc-500 text-sm")], [html.text("▲")])],
        ),
      ]),
      // Additional expanded content
      html.div([attr.class("px-4 pb-4")], [
        // Full Target URL section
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
              mouse.on_mouse_down_no_right(ShortUrlToggleExpanded(url.id)),
            ],
            [html.text(url.target_url)],
          ),
        ]),
        // Metadata grid
        html.div([attr.class("space-y-3 text-sm mb-4")], [
          html.div([attr.class("flex justify-between items-center")], [
            html.span([attr.class("text-zinc-500 shrink-0")], [
              html.text("Created By:"),
            ]),
            html.span([attr.class("text-zinc-300 truncate ml-2")], [
              html.text(url.created_by),
            ]),
          ]),
          html.div([attr.class("flex justify-between items-center")], [
            html.span([attr.class("text-zinc-500 shrink-0")], [
              html.text("Access Count:"),
            ]),
            html.span([attr.class("text-zinc-300 font-mono")], [
              html.text(int.to_string(url.access_count)),
            ]),
          ]),
          html.div([attr.class("flex justify-between items-center")], [
            html.span([attr.class("text-zinc-500 shrink-0")], [
              html.text("Created:"),
            ]),
            html.span([attr.class("text-zinc-300")], [
              html.text(
                birl.from_unix(url.created_at)
                |> birl.to_naive_date_string,
              ),
            ]),
          ]),
          html.div([attr.class("flex justify-between items-center")], [
            html.span([attr.class("text-zinc-500 shrink-0")], [
              html.text("Updated:"),
            ]),
            html.span([attr.class("text-zinc-300")], [
              html.text(
                birl.from_unix(url.updated_at)
                |> birl.to_naive_date_string,
              ),
            ]),
          ]),
        ]),
        // Action buttons
        html.div([attr.class("space-y-2")], [
          html.button(
            [
              attr.class(
                "w-full px-4 py-3 text-sm font-medium text-teal-400 border border-teal-600 bg-teal-500/10 hover:bg-teal-950/50 hover:text-teal-300 hover:border-teal-400 cursor-pointer transition-colors duration-200 rounded",
              ),
              mouse.on_mouse_down_no_right(ShortUrlCopyClicked(url.short_code)),
            ],
            [
              html.text(case model.copy_feedback == Some(url.short_code) {
                True -> "Copied!"
                False -> "Copy URL"
              }),
            ],
          ),
          html.button(
            [
              attr.class(case url.is_active {
                True ->
                  "w-full px-4 py-3 text-sm font-medium text-orange-400 border border-orange-600 bg-orange-500/10 hover:bg-orange-950/50 hover:text-orange-300 hover:border-orange-400 cursor-pointer transition-colors duration-200 rounded"
                False ->
                  "w-full px-4 py-3 text-sm font-medium text-teal-400 border border-teal-600 bg-teal-500/10 hover:bg-teal-950/50 hover:text-teal-300 hover:border-teal-400 cursor-pointer transition-colors duration-200 rounded"
              }),
              mouse.on_mouse_down_no_right(ShortUrlToggleActiveClicked(
                url.id,
                url.is_active,
              )),
            ],
            [
              html.text(case url.is_active {
                True -> "Deactivate"
                False -> "Activate"
              }),
            ],
          ),
          html.button(
            [
              attr.class(
                "w-full px-4 py-3 text-sm font-medium text-red-400 border border-red-600 bg-red-500/10 hover:bg-red-950/50 hover:text-red-300 hover:border-red-400 cursor-pointer transition-colors duration-200 rounded",
              ),
              mouse.on_mouse_down_no_right(ShortUrlDeleteClicked(url.id)),
            ],
            [html.text("Delete")],
          ),
        ]),
      ]),
    ],
  )
}

fn url_actions(model: Model) -> url_list.Callbacks(Msg) {
  url_list.Callbacks(
    model.session,
    model.short_url_kv.state,
    ShortUrlCopyClicked,
    ShortUrlToggleActiveClicked,
    ShortUrlToggleExpanded,
    ShortUrlDeleteClicked,
    ShortUrlDeleteConfirmClicked,
    fn() { ShortUrlDeleteCancelClicked },
  )
}

fn view_not_found(_requested_uri: Uri) -> List(Element(Msg)) {
  [
    ui.page_title("Page not found", "not-found"),
    ui.button_link("Go home", routes.Index, ui.ColorTeal, False),
  ]
}

// VIEW HELPERS ----------------------------------------------------------------

fn view_title(title: String, slug: String) -> Element(msg) {
  html.h1(
    [
      attr.id("article-title-" <> slug),
      attr.class(
        "text-2xl sm:text-3xl sm:h-10 md:text-4xl md:h-12 font-bold text-pink-700",
      ),
    ],
    [html.text(title)],
  )
}

fn view_subtitle(title: String, slug: String) -> Element(msg) {
  html.div([attr.id("article-subtitle-" <> slug), attr.class("page-subtitle")], [
    html.text(title),
  ])
}

fn view_error(error_string: String) -> Element(Msg) {
  ui.error_state(ui.ErrorGeneric, "Something went wrong", error_string, None)
}

fn view_article_listing_loading() -> List(Element(Msg)) {
  [
    ui.page_title("Articles", "article-list-title"),
    ui.loading_state("Loading articles...", None, ui.ColorNeutral),
  ]
}

fn view_internal_link(route: Route, content: List(Element(Msg))) -> Element(Msg) {
  html.a([attr.href(routes.to_string(route))], content)
}

fn view_djot_demo(content: String) -> List(Element(Msg)) {
  let preview_content = case content {
    "" -> [
      html.div([attr.class("text-zinc-500 italic text-center mt-8")], [
        html.text("Start typing in the editor to see the preview here..."),
      ]),
    ]
    _ -> jot_to_lustre.to_lustre(content)
  }

  [
    view_title("Djot Demo", "djot-demo"),
    html.div([attr.class("grid grid-cols-1 lg:grid-cols-2 gap-6")], [
      // Editor section
      html.section([attr.class("space-y-4")], [
        html.div([attr.class("flex items-center justify-between")], [
          html.h2([attr.class("text-xl text-pink-700 font-light")], [
            html.text("Editor"),
          ]),
          html.div([attr.class("text-xs text-zinc-500")], [
            html.text("Live preview updates as you type"),
          ]),
        ]),
        html.div([attr.class("relative")], [
          html.textarea(
            [
              attr.class(
                "w-full h-[400px] lg:h-[600px] bg-zinc-800 border border-zinc-600 rounded-lg p-4 font-mono text-sm text-zinc-100 resize-none focus:border-pink-700 focus:ring-1 focus:ring-pink-700 focus:outline-none transition-colors duration-200",
              ),
              attr.placeholder(
                "# Start typing your article content here...\n\n## Headings\n\n- Lists\n- Work too\n\n**Bold** and *italic* text\n\n[Link text](url)",
              ),
              attr.value(content),
              event.on_input(DjotDemoContentUpdated),
              attr.attribute("spellcheck", "false"),
            ],
            content,
          ),
          // Character count
          html.div(
            [
              attr.class(
                "absolute bottom-2 right-2 text-xs text-zinc-500 bg-zinc-800 px-2 py-1 rounded",
              ),
            ],
            [
              html.text(string.length(content) |> string.inspect),
              html.text(" chars"),
            ],
          ),
        ]),
      ]),
      // Preview section
      html.section([attr.class("space-y-4")], [
        html.div([attr.class("flex items-center justify-between")], [
          html.h2([attr.class("text-xl text-pink-700 font-light")], [
            html.text("Preview"),
          ]),
          html.div([attr.class("text-xs text-zinc-500")], [
            html.text("Rendered output"),
          ]),
        ]),
        html.div(
          [
            attr.class(
              "w-full h-[400px] lg:h-[600px] bg-zinc-900 border border-zinc-600 rounded-lg p-6 overflow-y-auto prose prose-invert prose-pink max-w-none",
            ),
          ],
          preview_content,
        ),
      ]),
    ]),
    // Quick reference section
    html.div(
      [attr.class("mt-8 p-4 bg-zinc-800 rounded-lg border border-zinc-700")],
      [
        html.h3([attr.class("text-lg text-pink-700 font-light")], [
          html.text("Quick Reference"),
        ]),
        html.p([attr.class("text-zinc-300")], [
          html.strong([], [html.text("Note: ")]),
          html.text(
            "The djot implementation is a work in progress. Not all features are supported yet.",
          ),
        ]),
        html.p([attr.class("mb-6")], [
          html.text("See the "),
          html.a(
            [
              attr.href(
                "https://htmlpreview.github.io/?https://github.com/jgm/djot/blob/master/doc/syntax.html",
              ),
              attr.class("text-zinc-300 underline"),
            ],
            [html.text("djot syntax documentation")],
          ),
          html.text(" for more details."),
        ]),
        html.div(
          [
            attr.class(
              "grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-4 text-sm",
            ),
          ],
          [
            html.div([], [
              html.h4([attr.class("text-pink-700 font-medium mb-2")], [
                html.text("Headings"),
              ]),
              html.code([attr.class("text-zinc-300")], [
                html.pre([attr.class("text-zinc-300")], [
                  html.text("# H1\n## H2\n### H3"),
                ]),
              ]),
            ]),
            html.div([], [
              html.h4([attr.class("text-pink-700 font-medium mb-2")], [
                html.text("Text"),
              ]),
              html.code([attr.class("text-zinc-300")], [
                html.pre([attr.class("text-zinc-300")], [
                  html.text("_italic_\n*bold*\n`code`"),
                ]),
              ]),
            ]),
            html.div([], [
              html.h4([attr.class("text-pink-700 font-medium mb-2")], [
                html.text("Lists"),
              ]),
              html.code([attr.class("text-zinc-300")], [
                html.pre([attr.class("text-zinc-300")], [
                  html.text("- item 1\n- item 2\n\n  - nested"),
                ]),
              ]),
            ]),
            html.div([], [
              html.h4([attr.class("text-pink-700 font-medium mb-2")], [
                html.text("Links"),
              ]),
              html.code([attr.class("text-zinc-300")], [
                html.pre([attr.class("text-zinc-300")], [
                  html.text("[text](url)\n[text](url){title=\"tooltip\"}"),
                ]),
              ]),
            ]),
            html.div([], [
              html.h4([attr.class("text-pink-700 font-medium mb-2")], [
                html.text("Code Blocks"),
              ]),
              html.code([attr.class("text-zinc-300")], [
                html.pre([attr.class("text-zinc-300")], [
                  html.text("```\ncode here\n```"),
                ]),
              ]),
            ]),
            html.div([], [
              html.h4([attr.class("text-pink-700 font-medium mb-2")], [
                html.text("Blockquotes"),
              ]),
              html.code([attr.class("text-zinc-300")], [
                html.pre([attr.class("text-zinc-300")], [
                  html.text("> quoted text"),
                ]),
              ]),
            ]),
          ],
        ),
      ],
    ),
  ]
}

const initial_djot = "# Quick Start for Markdown users

Djot is a lot like Markdown.  Here are some of the main
differences you need to be aware of in making the transition.

#### Blank lines

In djot you need blank lines around block-level
elements.  Hence, instead of

```
This is some text.
## My next heading
```

you must write

```
This is some text.

## My next heading
```

Instead of

````
This is some text.
``` lua
local foo = bar.baz or false
```
````

you must write

````
This is some text.

``` lua
local foo = bar.baz or false
```
````

Instead of

```
Text.
> a blockquote.
```

you must write

```
Text.

> a blockquote.
```

And instead of

```
Before a thematic break.
****
After a thematic break.
```

you must write

```
Before a thematic break.

****

After a thematic break.
```

#### Lists

A special case of this is that you always need a blank line before a
list, even if it's a sublist. So, while in Markdown you can write

```
- one
  - two
  - three
```

in djot you must write

```
- one

  - two
  - three
```

#### Headings

There are no Setext-style (underlined) headings, only ATX- (`#`) style.

Heading content can extend over several lines, which may or
may not be preceded by `#` characters:

```
## This is a single
## level-2 heading

### This is a single
level-3 heading
```

As a result, headings must always have a blank line following.

Trailing `#` characters in a heading are read as part of the
content and not ignored.

#### Code blocks

There are no indented code blocks, only fenced with ` ``` `.

#### Block quotes

You need a space after the `>` character, unless it is followed
by a newline.

#### Emphasis

Use single `_` delimiters for regular emphasis and
single `*` delimiters for strong emphasis.

#### Links

There is no special syntax for adding a title to a link, as
in Markdown:

```
[link](http://example.com \"Go to my website\")
```

If you want a title attribute on a link, use the general attribute syntax:

```
[link](http://example.com){title=\"Go to my website\"}
```

#### Hard line breaks

In Markdown you can create a hard line break by ending a line
with two spaces. In djot you use a backslash before the newline.

```
A new\\
line.
```

#### Raw HTML

In Markdown you can just insert raw HTML \"as is.\"  In djot,
you must mark it as raw HTML:

````
This is raw HTML: `<a id=\"foo\">`{=html}.

Here is a raw HTML block:

``` =html
<table>
<tr><td>foo</td></tr>
</table>
```
````

#### Tables

Pipe tables always require a pipe character at the start and end
of each line, unlike in many Markdown implementations.  So, this
is not a table:

```
a|b
-|-
1|2
```

but this is:

```
| a | b |
| - | - |
| 1 | 2 |
```


#### That's enough to get started!

Here we have just focused on things that might trip up
Markdown users.  If you keep these in mind, you should be
able to start using djot without looking at any more
documentation.

However, we haven't discussed any of the things
you can do in djot but not Markdown. See the [syntax
description](https://htmlpreview.github.io/?https://github.com/jgm/djot/blob/master/doc/syntax.html)
to find about the new constructions that are available.
"

// UI COMPONENTS SHOWCASE -----------------------------------------------------

// Exercise the real composer and tab controls without opening a socket.
fn sample_chat(msg: chat.Msg) -> Msg {
  SampleChanged(fn(s) {
    let m = s.preview
    let preview = case msg {
      chat.Changed(draft) -> chat.Model(..m, draft:)
      chat.Submit ->
        case chat.can_submit(m) {
          False -> m
          True -> {
            let n = list.length(m.posts) + 1
            let post =
              chat.Post(
                int.to_string(n),
                string.trim(m.draft),
                True,
                n * 60_000,
                "",
                "defenders",
                "",
                chat.plain,
              )
            chat.Model(..m, posts: [post, ..m.posts], draft: "")
          }
        }
      _ -> m
    }
    Samples(..s, preview:)
  })
}

fn sample_attachment(samples: Samples) -> chat.Model {
  chat.Model(
    ..chat.init("sample-attachment"),
    status: chat.Online,
    can_send: True,
    attachment: samples.selected_file,
  )
}

fn view_ui_components(
  samples: Samples,
  tab: routes.ExampleTab,
) -> List(Element(Msg)) {
  let toggle_options =
    SampleChanged(fn(s) {
      Samples(
        ..s,
        preview: chat.Model(..s.preview, options: !s.preview.options),
      )
    })
  let toggle_actions =
    SampleChanged(fn(s) { Samples(..s, private_actions: !s.private_actions) })
  let private =
    ui.Tab(
      routes.UiComponents(routes.Private),
      "Private",
      0,
      html.div([attr.class("flex flex-col flex-1 min-h-0 gap-2")], [
        ui.conversation_header(
          routes.Chat,
          2,
          "Sam",
          "Online",
          ui.ColorGreen,
          samples.preview.options,
          Some(toggle_options),
        ),
        case samples.preview.options {
          True ->
            ui.conversation_options(toggle_options, [
              ui.help_text("Up to 500 messages · 7 days"),
              ui.reply_link("Sam", "Is tomorrow still good?", toggle_options),
              html.div([attr.class("pt-12")], [ui.latest_button(3, toggle_options)]),
            ])
          False -> element.none()
        },
        ui.chat_log("No messages yet.", [
          #(
            "removed",
            ui.chat_message(
              "Sam",
              False,
              "09:42",
              element.none(),
              ui.MessageDeleted,
              None,
            ),
          ),
          #(
            "file",
            ui.chat_message(
              "You",
              True,
              "09:42",
              element.none(),
              ui.MessageFile("notes.txt", "data:text/plain,Example", False),
              None,
            ),
          ),
          #(
            "sending",
            ui.chat_message(
              "You",
              True,
              "Sending…",
              element.none(),
              ui.MessageFollowup("See you there."),
              None,
            ),
          ),
          #(
            "2",
            html.div([], [
              ui.chat_message(
                "You",
                True,
                "09:41",
                html.div([attr.class("flex items-center gap-2")], [
                  ui.status_badge("Read", ui.ColorTeal),
                  ui.message_menu(
                    "sample",
                    samples.private_actions,
                    toggle_actions,
                  ),
                ]),
                ui.MessageText(samples.private_reply),
                None,
              ),
              html.text(samples.private_reaction),
              case samples.private_actions {
                False -> element.none()
                True ->
                  ui.message_actions("sample", toggle_actions, [
                    ui.compact_action(
                      "Edit",
                      "Edit message",
                      ui.ColorTeal,
                      ui.ButtonStateNormal,
                      SampleChanged(fn(s) {
                        Samples(
                          ..s,
                          private_actions: False,
                          private_editor: Some(s.private_reply),
                        )
                      }),
                    ),
                    ui.emoji_bar(
                      ["👍", "❤️", "😂", "🎉", "👀", "🙏"],
                      Some(samples.private_reaction),
                      fn(emoji) {
                        SampleChanged(fn(s) {
                          Samples(
                            ..s,
                            private_actions: False,
                            private_reaction: case s.private_reaction == emoji {
                              True -> ""
                              False -> emoji
                            },
                          )
                        })
                      },
                    ),
                  ])
              },
            ]),
          ),
          #(
            "1",
            ui.chat_message(
              "Sam",
              False,
              "09:40",
              element.none(),
              ui.MessageText("Are you there?"),
              Some(
                SampleChanged(fn(s) {
                  Samples(
                    ..s,
                    preview: chat.Model(
                      ..s.preview,
                      error: "Report preview only. Nothing was sent.",
                    ),
                  )
                }),
              ),
            ),
          ),
        ]),
        ui.help_text(samples.preview.error),
        case samples.private_editor {
          Some(value) ->
            ui.edit_message_form(
              value,
              fn(new) {
                SampleChanged(fn(s) { Samples(..s, private_editor: Some(new)) })
              },
              case
                string.trim(value) == ""
                || string.trim(value) == samples.private_reply
              {
                True -> ui.ButtonStateDisabled
                False -> ui.ButtonStateNormal
              },
              SampleChanged(fn(s) {
                case s.private_editor {
                  Some(reply) if reply != "" ->
                    Samples(
                      ..s,
                      private_reply: string.trim(reply),
                      private_editor: None,
                    )
                  _ -> s
                }
              }),
              SampleChanged(fn(s) { Samples(..s, private_editor: None) }),
            )
          None ->
            ui.message_form(
              "Write a reply",
              samples.private_draft,
              fn(value) {
                SampleChanged(fn(s) { Samples(..s, private_draft: value) })
              },
              case string.trim(samples.private_draft) {
                "" -> ui.ButtonStateDisabled
                _ -> ui.ButtonStateNormal
              },
              SampleChanged(fn(s) {
                case string.trim(s.private_draft) {
                  "" -> s
                  reply -> Samples(..s, private_reply: reply, private_draft: "")
                }
              }),
            )
        },
      ]),
    )
  let url = "https://jst.dev/games"
  let share =
    ui.Tab(
      routes.UiComponents(routes.Links),
      "Links",
      0,
      ui.copy_field(
        "Games link",
        url,
        samples.copied,
        SampleChanged(fn(s) {
          clipboard_copy(url)
          Samples(..s, copied: True)
        }),
      ),
    )
  let sample_panel =
    html.section([attr.class("space-y-4")], [
      html.h2([attr.class("text-lg font-semibold")], [
        html.text("Tabs and compact chat"),
      ]),
      html.div([attr.class("max-w-md h-[26rem]")], [
        ui.tabbed_panel(
          "sample",
          "Panel examples",
          html.div([attr.class("flex w-full items-center gap-1")], [
            html.div([attr.class("min-w-0 flex-1")], [
              case tab {
                routes.Private ->
                  ui.participant(
                    board.piece("A"),
                    "Computer",
                    "Computer · Attackers to move",
                    True,
                    Some("is thinking…"),
                  )
                _ ->
                  ui.participant(
                    board.piece("D"),
                    "You",
                    "You · Defenders",
                    tab == routes.ChatExample,
                    None,
                  )
              },
            ]),
            ui.quiet_action(
              "Reset",
              "Reset example",
              SampleHome(fn(s) {
                let initial = initial_samples()
                Samples(
                  ..s,
                  preview: initial.preview,
                  private_draft: "",
                  private_reply: initial.private_reply,
                  copied: False,
                  panel_help: False,
                  panel_sound: True,
                )
              }),
            ),
            ui.disclosure(
              "Help",
              ui.Popover("sample-help", "Example help"),
              samples.panel_help,
              SampleChanged(fn(s) { Samples(..s, panel_help: !samples.panel_help) }),
              [ui.help_text("Try sending a sample in Chat. Use the arrow keys to switch tabs.")],
            ),
            ui.sound_toggle(
              "Example sound",
              samples.panel_sound,
              SampleChanged(fn(s) { Samples(..s, panel_sound: !s.panel_sound) }),
            ),
          ]),
          [
            private,
            ui.Tab(
              routes.UiComponents(routes.Request),
              "Request",
              0,
              ui.inline_form(
                "Your name (optional)",
                "Name (optional)",
                samples.username,
                fn(name) {
                  SampleChanged(fn(s) { Samples(..s, username: name) })
                },
                "Start chat",
                ui.ButtonStateNormal,
                SampleHome(fn(s) { Samples(..s, username: "") }),
              ),
            ),
            ui.Tab(
              routes.UiComponents(routes.ChatExample),
              "Chat",
              samples.preview.unread,
              element.map(chat_room.thread(samples.preview), sample_chat),
            ),
            share,
          ],
          routes.UiComponents(tab),
        ),
      ]),
    ])

  [
    ui.page_header(
      "UI Components",
      Some("Showcase of all available UI components"),
    ),
    // Logotype
    html.section([attr.class("space-y-6")], [
      ui.card_with_title("brand-icons", "Logotype", [
        html.div(
          [
            attr.class(
              "grid grid-cols-1 sm:grid-cols-2 gap-10 justify-items-center",
            ),
          ],
          [
            html.div([attr.class("flex flex-col items-center gap-4 p-4")], [
              icon.view(
                [attr.class("h-24 w-full text-zinc-100 mx-auto")],
                icon.Logo,
              ),
              html.p([attr.class("text-sm text-zinc-400 text-center")], [
                html.text("Standard"),
              ]),
            ]),
            html.div([attr.class("flex flex-col items-center gap-4 p-4")], [
              icon.view(
                [attr.class("h-24 w-full text-pink-600 mx-auto")],
                icon.LogoCustom("#2dd4bf88", "#a1a1aa88"),
              ),
              html.p([attr.class("text-sm text-zinc-400 text-center")], [
                html.text("Custom Colors"),
              ]),
            ]),
            html.div([attr.class("flex flex-col items-center gap-4 p-4")], [
              icon.view(
                [attr.class("h-24 w-full text-pink-600 mx-auto")],
                icon.LogoCustomWithBackground("#ccc", "#f80", "#333"),
              ),
              html.p([attr.class("text-sm text-zinc-400 text-center")], [
                html.text("Custom Colors With Background"),
              ]),
            ]),
          ],
        ),
      ]),
    ]),
    // Loading States Section
    html.section([attr.class("space-y-6")], [
      ui.card_with_title("loading-states", "Loading States", [
        html.h3([attr.class("text-lg font-medium text-zinc-100 mb-4")], [
          html.text("Loading Indicators"),
        ]),
        html.div([attr.class("space-y-6")], [
          // All color variants for loading
          html.div([attr.class("grid grid-cols-2 md:grid-cols-3 gap-4")], [
            ui.loading("Loading...", ui.ColorNeutral),
            ui.loading("Loading...", ui.ColorPink),
            ui.loading("Loading...", ui.ColorTeal),
            ui.loading("Loading...", ui.ColorOrange),
            ui.loading("Loading...", ui.ColorRed),
            ui.loading("Loading...", ui.ColorGreen),
          ]),
        ]),
        html.h3([attr.class("text-lg font-medium text-zinc-100 mb-4 mt-8")], [
          html.text("Loading Bars"),
        ]),
        html.div([attr.class("space-y-4")], [
          ui.loading_bar(ui.ColorNeutral),
          ui.loading_bar(ui.ColorPink),
          ui.loading_bar(ui.ColorTeal),
          ui.loading_bar(ui.ColorOrange),
          ui.loading_bar(ui.ColorRed),
          ui.loading_bar(ui.ColorGreen),
        ]),
        html.h3([attr.class("text-lg font-medium text-zinc-100 mb-4 mt-8")], [
          html.text("Full Loading States"),
        ]),
        html.div([attr.class("space-y-6")], [
          ui.loading_state(
            "Loading content...",
            Some("Please wait while we fetch your data"),
            ui.ColorTeal,
          ),
          ui.loading_state(
            "Processing...",
            Some("This may take a few moments"),
            ui.ColorOrange,
          ),
        ]),
      ]),
    ]),
    // Buttons Section
    html.section([attr.class("space-y-6")], [
      ui.card_with_title("buttons", "Buttons", [
        html.h3([attr.class("text-lg font-medium text-zinc-100 mb-4")], [
          html.text("Button Variants"),
        ]),
        // Neutral Variant - All States
        html.div([attr.class("mb-6")], [
          html.h4([attr.class("text-md font-medium text-zinc-400 mb-3")], [
            html.text("Neutral"),
          ]),
          html.div([attr.class("flex flex-wrap gap-3")], [
            ui.button("Normal", ui.ColorNeutral, ui.ButtonStateNormal, NoOp),
            ui.button("Pending", ui.ColorNeutral, ui.ButtonStatePending, NoOp),
            ui.button("Disabled", ui.ColorNeutral, ui.ButtonStateDisabled, NoOp),
          ]),
        ]),
        // Pink Variant - All States
        html.div([attr.class("mb-6")], [
          html.h4([attr.class("text-md font-medium text-pink-400 mb-3")], [
            html.text("Pink"),
          ]),
          html.div([attr.class("flex flex-wrap gap-3")], [
            ui.button("Normal", ui.ColorPink, ui.ButtonStateNormal, NoOp),
            ui.button("Pending", ui.ColorPink, ui.ButtonStatePending, NoOp),
            ui.button("Disabled", ui.ColorPink, ui.ButtonStateDisabled, NoOp),
          ]),
        ]),
        // Teal Variant - All States
        html.div([attr.class("mb-6")], [
          html.h4([attr.class("text-md font-medium text-teal-400 mb-3")], [
            html.text("Teal"),
          ]),
          html.div([attr.class("flex flex-wrap gap-3")], [
            ui.button("Normal", ui.ColorTeal, ui.ButtonStateNormal, NoOp),
            ui.button("Pending", ui.ColorTeal, ui.ButtonStatePending, NoOp),
            ui.button("Disabled", ui.ColorTeal, ui.ButtonStateDisabled, NoOp),
          ]),
        ]),
        // Orange Variant - All States
        html.div([attr.class("mb-6")], [
          html.h4([attr.class("text-md font-medium text-orange-400 mb-3")], [
            html.text("Orange"),
          ]),
          html.div([attr.class("flex flex-wrap gap-3")], [
            ui.button("Normal", ui.ColorOrange, ui.ButtonStateNormal, NoOp),
            ui.button("Pending", ui.ColorOrange, ui.ButtonStatePending, NoOp),
            ui.button("Disabled", ui.ColorOrange, ui.ButtonStateDisabled, NoOp),
          ]),
        ]),
        // Red Variant - All States
        html.div([attr.class("mb-6")], [
          html.h4([attr.class("text-md font-medium text-red-400 mb-3")], [
            html.text("Red"),
          ]),
          html.div([attr.class("flex flex-wrap gap-3")], [
            ui.button("Normal", ui.ColorRed, ui.ButtonStateNormal, NoOp),
            ui.button("Pending", ui.ColorRed, ui.ButtonStatePending, NoOp),
            ui.button("Disabled", ui.ColorRed, ui.ButtonStateDisabled, NoOp),
          ]),
        ]),
        // Green Variant - All States
        html.div([attr.class("mb-6")], [
          html.h4([attr.class("text-md font-medium text-green-400 mb-3")], [
            html.text("Green"),
          ]),
          html.div([attr.class("flex flex-wrap gap-3")], [
            ui.button("Normal", ui.ColorGreen, ui.ButtonStateNormal, NoOp),
            ui.button("Pending", ui.ColorGreen, ui.ButtonStatePending, NoOp),
            ui.button("Disabled", ui.ColorGreen, ui.ButtonStateDisabled, NoOp),
          ]),
        ]),
        html.h3([attr.class("text-lg font-medium text-zinc-100 mb-4 mt-8")], [
          html.text("Menu Buttons"),
        ]),
        html.div(
          [attr.class("max-w-sm")],
          list.map(
            [
              #(ui.ColorNeutral, ui.ButtonStateNormal, "Neutral Menu (Normal)"),
              #(
                ui.ColorNeutral,
                ui.ButtonStatePending,
                "Neutral Menu (Pending)",
              ),
              #(
                ui.ColorNeutral,
                ui.ButtonStateDisabled,
                "Neutral Menu (Disabled)",
              ),
              #(ui.ColorPink, ui.ButtonStateNormal, "Pink Menu (Normal)"),
              #(ui.ColorPink, ui.ButtonStatePending, "Pink Menu (Pending)"),
              #(ui.ColorPink, ui.ButtonStateDisabled, "Pink Menu (Disabled)"),
              #(ui.ColorTeal, ui.ButtonStateNormal, "Teal Menu (Normal)"),
              #(ui.ColorTeal, ui.ButtonStatePending, "Teal Menu (Pending)"),
              #(ui.ColorTeal, ui.ButtonStateDisabled, "Teal Menu (Disabled)"),
              #(ui.ColorOrange, ui.ButtonStateNormal, "Orange Menu (Normal)"),
              #(ui.ColorOrange, ui.ButtonStatePending, "Orange Menu (Pending)"),
              #(
                ui.ColorOrange,
                ui.ButtonStateDisabled,
                "Orange Menu (Disabled)",
              ),
              #(ui.ColorRed, ui.ButtonStateNormal, "Red Menu (Normal)"),
              #(ui.ColorRed, ui.ButtonStatePending, "Red Menu (Pending)"),
              #(ui.ColorRed, ui.ButtonStateDisabled, "Red Menu (Disabled)"),
              #(ui.ColorGreen, ui.ButtonStateNormal, "Green Menu (Normal)"),
              #(ui.ColorGreen, ui.ButtonStatePending, "Green Menu (Pending)"),
              #(ui.ColorGreen, ui.ButtonStateDisabled, "Green Menu (Disabled)"),
            ],
            fn(btn_var) {
              let #(color, state, text) = btn_var
              ui.button_menu(text, color, state, NoOp)
            },
          ),
        ),
      ]),
    ]),
    html.section([attr.class("my-6")], [
      ui.context_heading(
        "Games",
        routes.Games,
        "Hnefatafl",
        "sample-context-title",
        ui.status_badge("Room ABCD2345", ui.ColorNeutral),
      ),
      html.div([attr.class("max-w-sm")], [
        ui.panel_card("sample-choices", [
          ui.flex_between(
            html.h2([attr.class("text-lg font-semibold")], [html.text("Choose your side")]),
            ui.sound_toggle("Sample game sound", samples.choice_sound, SampleChanged(fn(s) {
              Samples(..s, choice_sound: !s.choice_sound)
            })),
          ),
          html.div([attr.class("mt-4 grid auto-rows-fr gap-2")], [
            ui.icon_choice(
              board.piece("D"), "Defenders", "Guard the king · Go first",
              samples.choice, False, ui.ColorTeal,
              SampleChanged(fn(s) { Samples(..s, choice: True) }),
            ),
            ui.icon_choice(
              board.piece("A"), "Attackers", "Surround the king",
              !samples.choice, False, ui.ColorPink,
              SampleChanged(fn(s) { Samples(..s, choice: False) }),
            ),
          ]),
        ]),
      ]),
    ]),
    element.map(ui.game_card(grid_page.feature()), fn(action) {
      GridMsg(live_grid.Action(action))
    }),
    html.section([attr.class("my-6 space-y-3")], [
      ui.flex_between(
        html.h2([attr.class("text-lg font-semibold")], [html.text("Board tools")]),
        ui.close_button("Clear selection", SampleChanged(fn(s) { Samples(..s, cell_selected: False) })),
      ),
      ui.help_text("Try the node tool with a pointer or keyboard. Gold rings show full and half charge. The second node is disabled."),
      ui.choice_strip("Board tool state", [
        #("Idle", !samples.cell_selected, SampleChanged(fn(s) { Samples(..s, cell_selected: False) })),
        #("Selected", samples.cell_selected, SampleChanged(fn(s) { Samples(..s, cell_selected: True) })),
      ]),
      ui.radial_menu("Junction actions", [
        ui.radial_action("Shooter", "3", grid_page.device_icon(grid.Shooter), ui.ColorOrange, True, SampleChanged(fn(s) { Samples(..s, cell_selected: True) })),
        ui.radial_action("Shield", "2", grid_page.device_icon(grid.Shield), ui.ColorTeal, False, NoOp),
        ui.radial_action("Connect", "", element.none(), ui.ColorNeutral, True, SampleChanged(fn(s) { Samples(..s, cell_selected: True) })),
      ], SampleChanged(fn(s) { Samples(..s, cell_selected: False) })),
      html.div([attr.class("w-28")], [
        ui.board_tool(
          "Select node tool", ui.ColorTeal, False, samples.cell_selected,
          SampleChanged(fn(s) { Samples(..s, cell_selected: !s.cell_selected) }),
          [mouse.primary_down(SampleChanged(fn(s) {
            Samples(..s, cell_selected: !s.cell_selected)
          }))],
          [html.text("Node")],
        ),
      ]),
      html.div([attr.class("grid grid-cols-2 w-28 bg-zinc-950/40")], [
        ui.board_cell(
          "Teal node", samples.cell_selected, False,
          SampleChanged(fn(s) { Samples(..s, cell_selected: !s.cell_selected) }),
          True,
          [mouse.primary_down(SampleChanged(fn(s) {
            Samples(..s, cell_selected: !s.cell_selected)
          }))],
          grid_page.piece(grid.Teal, "2", False, grid.storage_limit),
        ),
        ui.board_cell(
          "Pink node", False, True, NoOp, False, [],
          grid_page.piece(grid.Pink, "1", False, grid.unit),
        ),
      ]),
    ]),
    sample_panel,
    // Form Components Section
    html.section([attr.class("space-y-6")], [
      ui.card_with_title("form-components", "Form Components", [
        html.h3([attr.class("text-lg font-medium text-zinc-100 mb-4")], [
          html.text("Input Fields"),
        ]),
        html.div([attr.class("max-w-md space-y-6")], [
          ui.help_text("Choose a sample file. Nothing is uploaded."),
          case samples.selected_file {
            chat.Empty ->
              element.map(ui.file_picker(chat.Pick), SampleAttachment)
            chat.Chosen(_) ->
              element.map(
                chat_index.composer(sample_attachment(samples)),
                SampleAttachment,
              )
          },
          ui.attachment_confirmation(
            "notes.txt",
            "TXT · 28 KiB",
            "",
            "",
            "Sending…",
            ui.ButtonStatePending,
            SampleChanged(fn(s) { s }),
            SampleChanged(fn(s) { s }),
          ),
          ui.form_input(
            "Email",
            samples.email,
            "Enter your email",
            "email",
            True,
            None,
            fn(value) { SampleChanged(fn(s) { Samples(..s, email: value) }) },
          ),
          ui.form_field_with_error(
            "Error State",
            "sample-required",
            "sample-required",
            "text",
            True,
            samples.error_field,
            Some(fn(value) {
              SampleChanged(fn(s) { Samples(..s, error_field: value) })
            }),
            case samples.error_field {
              "" -> Some("This field is required")
              _ -> None
            },
            [attr.placeholder("Type to clear the error")],
          ),
          ui.form_textarea(
            "Description",
            samples.description,
            "Enter description",
            "h-32",
            False,
            None,
            fn(value) {
              SampleChanged(fn(s) { Samples(..s, description: value) })
            },
          ),
        ]),
      ]),
    ]),
    html.section([attr.class("space-y-6")], [
      ui.card_with_title("dropdowns", "Dropdowns", [
        ui.form_select(
          "Role",
          "sample-role",
          "role",
          [#("", "No role"), #("User", "User")],
          samples.role,
          fn(role) { SampleChanged(fn(s) { Samples(..s, role:) }) },
          [],
        ),
        ui.form_select(
          "Disabled role",
          "sample-role-disabled",
          "disabled-role",
          [#("User", "User")],
          "User",
          fn(_) { NoOp },
          [attr.disabled(True)],
        ),
        html.div([attr.class("grid grid-cols-2 gap-3")], [
          ui.compact_number(
            "Time (ms)",
            samples.budget,
            "0",
            "5000",
            "1",
            fn(budget) { SampleChanged(fn(s) { Samples(..s, budget:) }) },
            False,
          ),
          ui.compact_number(
            "Disabled limit",
            "5000",
            "0",
            "5000",
            "1",
            fn(_) { NoOp },
            True,
          ),
        ]),
        ui.labeled_compact_select(
          "Selected role",
          [#("", "No role"), #("User", "User")],
          samples.role,
          fn(role) { SampleChanged(fn(s) { Samples(..s, role:) }) },
          False,
        ),
        ui.compact_select(
          "Game in this room",
          [#("2", "Current · 2"), #("1", "Game 1")],
          samples.round,
          fn(round) { SampleChanged(fn(s) { Samples(..s, round:) }) },
        ),
        ui.compact_form_select(
          "Disabled opponent", [#("", "Share a player link")],
          "", fn(_) { NoOp }, [attr.disabled(True)],
        ),
      ]),
      ui.card_with_title("native-forms", "Form controls and choices", [
        ui.post_form("/ui-components", [], NoOp, [
          ui.form_field(
            "Search",
            "sample-search",
            "search",
            "search",
            False,
            samples.search,
            Some(fn(search) { SampleChanged(fn(s) { Samples(..s, search:) }) }),
            [attr.placeholder("Name or email")],
          ),
          html.div([attr.class("flex flex-col items-start sm:flex-row sm:gap-6")], [
            ui.form_checkbox(
              "Show my username in chat and game invitation lists",
              "public",
              True,
              samples.public_account,
              fn(public) {
                SampleChanged(fn(s) { Samples(..s, public_account: public) })
              },
            ),
            ui.form_checkbox("Read-only setting", "readonly", False, False, fn(_) {
              NoOp
            }),
          ]),
          ui.scope_heading(),
          ui.scope_group(
            "URLs",
            samples.scope_open,
            SampleChanged(fn(s) { Samples(..s, scope_open: !s.scope_open) }),
            ui.scoped_checkbox(
              "URLs Use",
              "user",
              "urls",
              !samples.global,
              samples.personal || samples.global,
              False,
              "Use",
              fn(on) { SampleChanged(fn(s) { Samples(..s, personal: on) }) },
            ),
            ui.scoped_checkbox(
              "URLs Manage",
              "admin",
              "urls",
              True,
              samples.global,
              False,
              "Manage",
              fn(on) { SampleChanged(fn(s) { Samples(..s, global: on) }) },
            ),
            [
              ui.scope_row(
                "Disable links",
                "url.disable",
                ui.scoped_checkbox(
                  "Use · url.disable · url.{subject}.*",
                  "act",
                  "url.disable",
                  !samples.global,
                  samples.personal || samples.global,
                  False,
                  "url.{subject}.*",
                  fn(on) { SampleChanged(fn(s) { Samples(..s, personal: on) }) },
                ),
                ui.scoped_checkbox(
                  "Manage · url.disable · url.*",
                  "wide",
                  "url.disable",
                  True,
                  samples.global,
                  False,
                  "url.*",
                  fn(on) { SampleChanged(fn(s) { Samples(..s, global: on) }) },
                ),
              ),
            ],
          ),
          ui.scoped_checkbox(
            "Partially selected service",
            "sample",
            "mixed",
            False,
            False,
            True,
            "Mixed selection",
            fn(_) { NoOp },
          ),
          ui.choice_table(#("Permission", "Access", "Delegate"), [
            #(
              "Create articles",
              ui.checkbox(
                "Use · Create articles",
                "act",
                "create",
                True,
                samples.act,
                fn(act) { SampleChanged(fn(s) { Samples(..s, act:) }) },
              ),
              ui.checkbox(
                "Delegate · Create articles",
                "delegate",
                "create",
                True,
                samples.can_delegate,
                fn(can_delegate) {
                  SampleChanged(fn(s) { Samples(..s, can_delegate:) })
                },
              ),
            ),
            #(
              "Publish articles",
              ui.checkbox(
                "Manage · Publish articles",
                "act",
                "publish",
                False,
                False,
                fn(_) { NoOp },
              ),
              ui.checkbox(
                "Delegate · Publish articles",
                "delegate",
                "publish",
                False,
                False,
                fn(_) { NoOp },
              ),
            ),
          ]),
          ui.help_text(
            "Try the options above. This example does not save changes.",
          ),
          html.div([attr.class("flex flex-wrap gap-3 mt-4")], [
            ui.submit("Save", ui.ColorTeal, ui.ButtonStateDisabled),
            ui.button_link(
              "Current page",
              routes.UiComponents(tab),
              ui.ColorPink,
              True,
            ),
            ui.button_link("Articles", routes.Articles, ui.ColorNeutral, False),
          ]),
        ]),
      ]),
      ui.card("details", [
        ui.disclosure(
          "Expandable details",
          ui.WithBadge(ui.status_badge("Example", ui.ColorNeutral)),
          samples.expanded,
          SampleChanged(fn(s) { Samples(..s, expanded: !s.expanded) }),
          [
            ui.help_text(
              "Open and close this section with a click, Enter or Space.",
            ),
          ],
        ),
        ui.disclosure(
          "Plain details",
          ui.Plain("game-rules text-sm leading-relaxed space-y-3 text-zinc-400"),
          samples.plain_expanded,
          SampleChanged(fn(s) {
            Samples(..s, plain_expanded: !s.plain_expanded)
          }),
          [ui.help_text("Used for game instructions and private links.")],
        ),
      ]),
      ui.card_with_title("toolbar-actions", "Compact actions", [
        html.div([attr.class("flex flex-wrap gap-2")], [
          ui.compact_action("Details", "Show details", ui.ColorTeal, ui.ButtonStateNormal, UiModalToggled),
          ui.compact_action("Pending", "Pending", ui.ColorTeal, ui.ButtonStatePending, NoOp),
          ui.compact_action("Disabled", "Disabled", ui.ColorNeutral, ui.ButtonStateDisabled, NoOp),
        ]),
      ]),
      ui.card_with_title("action-summary", "Action summary", [
        ui.status_badge("article.edit", ui.ColorNeutral),
        ui.choice_table(#("Person", "Access", "Delegate"), [
          #("You", ui.help_text("Use · article.{subject}.*"), html.text("—")),
          #(
            "@example-long-username-for-small-screens",
            html.text("—"),
            ui.help_text("article.*"),
          ),
        ]),
      ]),
      ui.card_with_title("menu-items", "Menu items", [
        ui.menu_link("Articles", ui.ColorTeal, routes.Articles),
        ui.button_menu_custom(
          [html.text("Custom menu item")],
          ui.ColorNeutral,
          ui.ButtonStateNormal,
          NoOp,
        ),
      ]),
    ]),
    // Status & Feedback Section
    html.section([attr.class("space-y-6")], [
      ui.card_with_title("status-feedback", "Status & Feedback", [
        html.h3([attr.class("text-lg font-medium text-zinc-100 mb-4")], [
          html.text("Status Badges"),
        ]),
        html.div([attr.class("flex flex-wrap gap-4 mb-8")], [
          ui.status_badge("Neutral", ui.ColorNeutral),
          ui.status_badge("Active", ui.ColorGreen),
          ui.status_badge("Pending", ui.ColorOrange),
          ui.status_badge("Error", ui.ColorRed),
          ui.status_badge("Info", ui.ColorTeal),
          ui.status_badge("Primary", ui.ColorPink),
          ui.status_action(
            "Details",
            ui.ColorTeal,
            "Open example dialog",
            UiModalToggled,
          ),
        ]),
        html.h3([attr.class("text-lg font-medium text-zinc-100 mb-4")], [
          html.text("Notices"),
        ]),
        html.div([attr.class("space-y-4")], [
          ui.notice("Neutral message", ui.ColorNeutral, True, Some(NoOp)),
          ui.notice("Success message", ui.ColorGreen, True, Some(NoOp)),
          ui.notice("Warning message", ui.ColorOrange, True, Some(NoOp)),
          ui.notice("Error message", ui.ColorRed, True, Some(NoOp)),
          ui.notice("Info message", ui.ColorTeal, True, Some(NoOp)),
          ui.notice("Primary message", ui.ColorPink, False, None),
        ]),
      ]),
    ]),
    // Error States Section
    html.section([attr.class("space-y-6")], [
      ui.card_with_title("error-states", "Error States", [
        html.div([attr.class("space-y-8")], [
          ui.sign_in_required("manage users and roles", LoginFormToggled),
          ui.error_state(
            ui.ErrorNetwork,
            "Network Error",
            "Failed to connect to server",
            Some(NoOp),
          ),
          ui.error_state(
            ui.ErrorNotFound,
            "Not Found",
            "The requested resource was not found",
            None,
          ),
          ui.error_state(
            ui.ErrorPermission,
            "Access Denied",
            "You don't have permission to access this resource",
            Some(NoOp),
          ),
          ui.error_state(
            ui.ErrorGeneric,
            "Something Went Wrong",
            "An unexpected error occurred",
            Some(NoOp),
          ),
        ]),
      ]),
    ]),
    // Modal Section
    html.section([attr.class("space-y-6")], [
      ui.card_with_title("modals", "Modals", [
        html.h3([attr.class("text-lg font-medium text-zinc-100 mb-4")], [
          html.text("Modal Example"),
        ]),
        html.div([attr.class("space-y-4")], [
          ui.button_on_click(
            "Open Modal",
            ui.ColorTeal,
            ui.ButtonStateNormal,
            UiModalToggled,
          ),
          case samples.modal_open {
            True ->
              ui.action_form(NoOp, [
                ui.modal_backdrop(UiModalToggled),
                ui.modal(
                  "Example sign-in",
                  [
                    ui.form_input_with_focus(
                      "Username",
                      samples.username,
                      "Enter your username",
                      "text",
                      True,
                      None,
                      fn(username) {
                        SampleChanged(fn(s) { Samples(..s, username:) })
                      },
                      Some("example-username"),
                    ),
                    ui.login_failure_notice(True),
                  ],
                  [
                    ui.button_on_click(
                      "Cancel",
                      ui.ColorRed,
                      ui.ButtonStateNormal,
                      UiModalToggled,
                    ),
                    ui.login_button(ui.login_button_state("", "", False)),
                  ],
                  UiModalToggled,
                ),
              ])
            False -> element.none()
          },
          ui.simple_paragraph(
            "Open the modal to preview sign-in controls and error feedback.",
          ),
        ]),
      ]),
    ]),
    // Layout Components Section  
    html.section([attr.class("space-y-6")], [
      ui.card_with_title("layout-components", "Layout Components", [
        html.h3([attr.class("text-lg font-medium text-zinc-100 mb-4")], [
          html.text("Cards"),
        ]),
        html.div([attr.class("space-y-0")], [
          ui.card_with_title("card-with-title", "Card with Title", [
            html.p([attr.class("text-zinc-300")], [
              html.text("This is a card with a title section."),
            ]),
          ]),
          ui.glass_panel([
            html.h4([attr.class("text-lg font-medium text-zinc-100 mb-2")], [
              html.text("Glass Panel"),
            ]),
            html.p([attr.class("text-zinc-300")], [
              html.text("This panel has a glass-like effect."),
            ]),
          ]),
        ]),
        html.h3([attr.class("text-lg font-medium text-zinc-100 mb-4 mt-8")], [
          html.text("Empty States"),
        ]),
        ui.empty_state(
          "No Items Found",
          "There are no items to display at the moment.",
          Some(ui.button("Create New", ui.ColorTeal, ui.ButtonStateNormal, NoOp)),
        ),
      ]),
    ]),
    // Skeleton Loaders Section
    html.section([attr.class("space-y-6")], [
      ui.card_with_title("skeleton-loaders", "Skeleton Loaders", [
        html.h3([attr.class("text-lg font-medium text-zinc-100 mb-4")], [
          html.text("Loading Placeholders"),
        ]),
        html.div([attr.class("space-y-6")], [
          html.div([], [
            html.h4([attr.class("text-md font-medium text-zinc-200 mb-4")], [
              html.text("Text Skeleton"),
            ]),
            ui.skeleton_text(3),
          ]),
          html.div([], [
            html.h4([attr.class("text-md font-medium text-zinc-200 mb-4")], [
              html.text("Card Skeleton"),
            ]),
            ui.skeleton_card(),
          ]),
        ]),
      ]),
    ]),
    // Page Headers Section
    html.section([attr.class("space-y-6")], [
      ui.card_with_title("page-headers", "Page Headers", [
        html.h3([attr.class("text-lg font-medium text-zinc-100 mb-4")], [
          html.text("Page Header with Subtitle"),
        ]),
        ui.page_header(
          "Example Page Title",
          Some("This is a subtitle that provides additional context"),
        ),
        html.h3([attr.class("text-lg font-medium text-zinc-100 mb-4 mt-8")], [
          html.text("Page Title Only"),
        ]),
        ui.page_title(
          "A page title that wraps on narrow screens",
          "simple-page-title",
        ),
      ]),
    ]),
    // Typography & Links Section
    html.section([attr.class("space-y-6")], [
      ui.card_with_title("typography-links", "Typography & Links", [
        html.h3([attr.class("text-lg font-medium text-zinc-100 mb-4")], [
          html.text("Text Styles"),
        ]),
        html.div([attr.class("space-y-4")], [
          html.p([attr.class("text-zinc-300")], [
            html.text("Regular text with "),
            ui.link_primary("primary link", routes.UiComponents(tab)),
            html.text(" embedded."),
          ]),
        ]),
      ]),
    ]),
    // Layout Helpers Section
    html.section([attr.class("space-y-6")], [
      ui.card_with_title("layout-helpers", "Layout Helpers", [
        html.h3([attr.class("text-lg font-medium text-zinc-100 mb-4")], [
          html.text("Flex Between Layout"),
        ]),
        ui.flex_between(
          html.span([attr.class("text-zinc-300")], [html.text("Left content")]),
          html.span([attr.class("text-zinc-300")], [html.text("Right content")]),
        ),
        html.h3([attr.class("text-lg font-medium text-zinc-100 mb-4 mt-8")], [
          html.text("Example release details"),
        ]),
        ui.release_details("0123456789abcdef", "v123"),
        html.h3([attr.class("text-lg font-medium text-zinc-100 mb-4 mt-8")], [
          html.text("Content Container"),
        ]),
        ui.content_container([
          html.p([attr.class("text-zinc-300")], [
            html.text(
              "This content is wrapped in a container with consistent spacing.",
            ),
          ]),
          html.p([attr.class("text-zinc-300")], [
            html.text("Multiple elements get proper spacing between them."),
          ]),
        ]),
      ]),
    ]),
  ]
}

fn view_notifications(
  model: Model,
  tab: routes.ContactTab,
) -> List(Element(Msg)) {
  let chat =
    html.div([attr.class("grid gap-3 pt-1")], [
      element.map(chat_index.feedback(model.inbox), InboxMsg),
      case model.inbox.error != "" && model.inbox.status == chat.Online {
        True -> ui.button_link("All chats", routes.Chat, ui.ColorNeutral, False)
        False -> element.none()
      },
      case model.inbox.can_request {
        True ->
          html.div([attr.class("grid gap-3")], [
            ui.help_text(
              "I’ll get a link to join the chat and reply here. Other signed-in members with the link can also join and see up to seven days of messages, files and edits.",
            ),
            element.map(chat_index.composer(model.inbox), InboxMsg),
          ])
        False if model.inbox.status == chat.Online ->
          ui.help_text("Chat is unavailable for this account.")
        False -> element.none()
      },
    ])
  let push = case
    model.session == session.Unauthenticated
    || session.permission_any(model.session, ["notification.send"])
  {
    True -> view_notification_form(model)
    False -> ui.help_text("This account can’t send one-way messages.")
  }
  [
    ui.tabbed_panel(
      "push-me",
      "Contact",
      html.div([attr.class("pb-3")], [
        ui.page_title("Contact", "title-notifications"),
        ui.help_text(
          "Either way, I’ll get a push notification on my phone.",
        ),
      ]),
      [
        ui.Tab(routes.Notifications(routes.ContactChat), "Chat", 0, chat),
        ui.Tab(routes.Notifications(routes.OneWay), "One-way message", 0, push),
      ],
      routes.Notifications(tab),
    ),
  ]
}

fn view_notification_form(model: Model) -> Element(Msg) {
  html.div([attr.class("space-y-4")], [
    ui.help_text(
      "I’ll see your message in the notification. If you’re signed in, I’ll see your username too. Choose Chat if you’d like a reply here.",
    ),
    ui.form_textarea(
      label: "Message",
      value: model.notification_form_message,
      placeholder: "Write a message",
      height_class: "h-32",
      required: True,
      error: None,
      oninput: NotificationFormMessageUpdated,
    ),
    html.div([attr.class("ml-auto w-max")], [
      ui.button_on_click(
        case model.notification_sending {
          True -> "Sending..."
          False -> "Send message"
        },
        ui.ColorTeal,
        case
          model.notification_sending,
          string.trim(model.notification_form_message) == ""
        {
          True, _ -> ui.ButtonStatePending
          False, True -> ui.ButtonStateDisabled
          _, _ -> ui.ButtonStateNormal
        },
        NotificationSendClicked,
      ),
    ]),
  ])
}

// MAIN ------------------------------------------------------------------------

pub fn main() {
  // let app = lustre.application(init, update, view)
  let app = lustre.application(init, update_site, view)
  let assert Ok(_) = lustre.start(app, "#app", Nil)

  Nil
}

fn init(_) -> #(Model, Effect(Msg)) {
  let #(build, deploy_version) = release_info()
  let initial = result.unwrap(modem.initial_uri(), routes.to_uri(routes.Index))
  let uri = routes.clean_replay(initial)
  let cleanup = case uri == initial {
    True -> effect.none()
    False -> modem.replace(uri.path, uri.query, uri.fragment)
  }
  let route = routes.from_uri(uri)
  let access = access.empty(result.unwrap(uri.origin(uri), ""))
  // Keep invitation fragments out of generated navigation links.
  let base_uri = case route {
    routes.Join | routes.ChatRoom(..) | routes.Grid -> uri.Uri(..uri, fragment: None)
    _ -> uri
  }

  let base_model =
    Model(
      build:,
      deploy_version:,
      access:,
      route:,
      dashboard_initial: None,
      game: game.Model(..game_page(uri), auth: session.Pending),
      grid: live_grid.init(),
      lobby: lobby.init(),
      session: session.Pending,
      session_generation: 0,
      short_url_form_short_code: "",
      short_url_form_target_url: "",
      short_url_save: Ready,
      base_uri:,
      djot_demo_content: initial_djot,
      edit_view_mode: EditViewModeEdit,
      profile_menu_open: False,
      notice: Ready,
      samples: initial_samples(),
      delete_confirmation: None,
      copy_feedback: None,
      expanded_urls: set.new(),
      login_form_open: False,
      login_username: "",
      login_password: "",
      login_loading: False,
      login_failed: False,
      // Notification form fields
      notification_form_message: "",
      notification_sending: False,
      // profile state
      profile_user: NotInitialized,
      profile_notifications: alerts.Loading,
      profile_form: user.empty_fields,
      profile_form_unlisted: False,
      profile_form_new_password: "",
      profile_form_confirm_password: "",
      profile_form_old_password: "",
      profile_save: Ready,
      password_save: Ready,
      // debug realtime
      debug_connected: False,
      debug_targets: set.new(),
      debug_latest: dict.new(),
      debug_counts: dict.new(),
      debug_expanded: set.new(),
      debug_ws_retries: 0,
      debug_ws_status: "Disconnected",
      debug_ws_msg_count: 0,
      // realtime
      // realtime: rt_model,
      // realtime_time: "",
      // Article cache from WebSocket KV stream
      // article_cache: dict.new(),
      // Sync
      site_ws_started: False,
      site_generation: 0,
      site_socket: None,
      article_feed: article_feed.new(),
      article_edits: dict.new(),
      article_kv: sync.kv_new(
        id: "article_kv",
        bucket: "article",
        filter: None,
        encoder_key: json.string,
        encoder_value: article.encoder,
        decoder_key: decode.string,
        decoder_value: article.decoder(),
        start_revision: 0,
      ),
      short_url_kv: sync.kv_new(
        id: "url_short_kv",
        bucket: "url_short",
        filter: None,
        encoder_key: json.string,
        encoder_value: short_url.encoder,
        decoder_key: decode.string,
        decoder_value: short_url.decoder(),
        start_revision: 0,
      ),
      drafts: dict.new(),
      chat_join: "",
      inbox: chat.init(""),
      chat: chat.init(""),
      tools: tools.empty(0),
      sub_time: sync.sub_new(
        id: "sub_time",
        subject: "time.seconds",
        encoder_value: chat.encoder_time_msg,
        decoder_value: chat.decoder_time_msg(),
        start_revision: 0,
      ),
    )
  // Use the same route initialization for a pasted URL and a client-side link.
  let #(model, navigation) = update_navigation(base_model, uri)
  let #(model, site_socket) = ensure_site_socket(model)
  #(
    model,
    effect.batch([
      cleanup,
      modem.init(LocationChanged),
      dashboard_links(),
      navigation,
      site_socket,
      session.watch_changes(SessionChanged),
      session.auth_check(
        AuthCheckResponse(model.session_generation, _),
        model.base_uri,
      ),
      window_events.setup(WindowUnfocused),
    ]),
  )
}
