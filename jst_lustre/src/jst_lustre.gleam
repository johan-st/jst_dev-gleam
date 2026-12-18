// IMPORTS ---------------------------------------------------------------------

import article.{type Article, ArticleV1}
import birl
import games/hnefatafl as game
import gleam/dict.{type Dict}
import gleam/dynamic/decode.{type Decoder}
import gleam/int
import gleam/json
import gleam/list
import gleam/option.{type Option, None, Some}
import sync
import view/ui

// removed unused import: import gleam/result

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
import utils/persist.{type PersistentModel, PersistentModelV0, PersistentModelV1}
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
import view/page/article as view_article
import view/page/article_list
import view/page/chat_index
import view/page/chat_room
import view/page/debug as page_debug
import view/page/hnefatafl
import view/page/index
import view/page/url_index
import view/page/url_list

@external(javascript, "./app.ffi.mjs", "clipboard_copy")
fn clipboard_copy(text: String) -> Nil

@external(javascript, "./app.ffi.mjs", "set_timeout")
fn set_timeout(callback: fn() -> Nil, delay: Int) -> Nil

type SaveStatus {
  Ready
  Saving
  Saved(String)
  SaveFailed(String)
}

type Model {
  Model(
    base_uri: Uri,
    route: Route,
    game: game.Model,
    session: Session,
    djot_demo_content: String,
    edit_view_mode: EditViewMode,
    profile_menu_open: Bool,
    notice: String,
    debug_use_local_storage: Bool,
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
    profile_form_username: String,
    profile_form_email: String,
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
    article_kv: sync.KV(String, article.Article),
    short_url_kv: sync.KV(String, short_url.ShortUrl),
    chat_room_kv: sync.KV(String, chat.ChatRoom),
    chat_message_subscription: sync.Subscription(chat.ChatMessage),
    chat_user_name: Option(String),
    sub_time: sync.Subscription(chat.TimeMsg),
    short_url_form_short_code: String,
    short_url_form_target_url: String,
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
  GameMsg(game.Msg)
  UserNavigatedTo(uri: Uri)
  UserMouseDownNavigation(uri: Uri)
  ProfileMenuToggled
  ProfileMenuAction(msg: Msg)
  NoticeCleared
  PersistGotModel(opt: Option(PersistentModel))
  ArticleHovered(article: Article)
  ArticleGot(id: String, result: Result(Article, HttpError))
  ArticleDraftUpdatedSlug(article: Article, text: String)
  ArticleDraftUpdatedTitle(article: Article, text: String)
  ArticleDraftUpdatedLeading(article: Article, text: String)
  ArticleDraftUpdatedSubtitle(article: Article, text: String)
  ArticleDraftUpdatedContent(article: Article, content: String)
  ArticleUpdateResponse(id: String, result: Result(Article, HttpError))
  ArticleDraftSaveClicked(article: Article)
  ArticleDraftDiscardClicked(article: Article)
  ArticleCreateClicked
  ArticleCreateResponse(result: Result(Article, HttpError))
  ArticleDeleteClicked(article: Article)
  ArticleDeleteConfirmClicked(article: Article)
  ArticleDeleteCancelClicked
  ArticleDeleteResponse(id: String, result: Result(String, HttpError))
  ArticlePublishClicked(article: Article)
  ArticleUnpublishClicked(article: Article)
  AuthLoginResponse(result: Result(session.Session, HttpError))
  AuthLogoutClicked
  AuthLogoutResponse(result: Result(String, HttpError))
  AuthCheckClicked
  AuthCheckResponse(result: Result(session.Session, HttpError))
  AuthRefreshTimerFired
  AuthRefreshResponse(result: Result(session.Session, HttpError))
  DjotDemoContentUpdated(content: String)
  ShortUrlCreateClicked(short_code: String, target_url: String)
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
  DebugToggleLocalStorage
  GotLocalModelResult(res: Option(PersistentModel))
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
  ProfileFormUsernameUpdated(String)
  ProfileFormEmailUpdated(String)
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

  // Chat Request
  ChatRequestClicked
  ChatRequestResponse(Result(String, HttpError))
  ChatUserNameSet(String)

  // Sync
  WebSocketMsg(ws.WebSocketEvent)
}

fn update_with_localstorage(model: Model, msg: Msg) -> #(Model, Effect(Msg)) {
  case model.debug_use_local_storage {
    True -> {
      let #(new_model, effect) = update(model, msg)
      // let sync.KV(
      //   id:,
      //   state:,
      //   bucket:,
      //   filter:,
      //   revision:,
      //   data:,
      //   encoder_key:,
      //   encoder_value:,
      //   decoder_key:,
      //   decoder_value:,
      // ) = model.article_kv

      let articles =
        model.article_kv.data
        |> dict.to_list
        |> list.map(fn(kv) {
          case kv {
            #(_key, value) -> {
              value
            }
          }
        })

      case msg {
        ArticleGot(_, _) -> {
          persist.localstorage_set(
            persist.model_localstorage_key,
            persist.encode(PersistentModelV1(articles: articles)),
          )
        }
        _ -> Nil
      }
      #(new_model, effect)
    }
    False -> update(model, msg)
  }
}

fn update(model: Model, msg: Msg) -> #(Model, Effect(Msg)) {
  case msg {
    GameMsg(game.Created(id)) -> #(
      model,
      modem.push(routes.to_string(routes.Hnefatafl(id)), None, None),
    )
    GameMsg(action) -> {
      let #(next, effects) = game.update(model.game, action)
      #(Model(..model, game: next), effect.map(effects, GameMsg))
    }
    // LOCAL MODEL
    GotLocalModelResult(res) -> {
      let uri = routes.to_uri(model.route)
      case res {
        Some(persistent_model) -> {
          case persistent_model {
            PersistentModelV0 -> update_navigation(model, uri)
            PersistentModelV1(articles:) ->
              update_navigation(
                Model(
                  ..model,
                  debug_use_local_storage: True,
                  article_kv: model.article_kv
                    |> sync.kv_set_data(
                      articles
                      |> list.map(fn(article) { #(article.id, article) })
                      |> dict.from_list,
                    ),
                ),
                uri,
              )
          }
        }
        None -> {
          Model(..model, debug_use_local_storage: False)
          |> update_navigation(uri)
          |> fetch_articles_model()
        }
      }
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
    UserNavigatedTo(uri) -> {
      let #(next, effects) = update_navigation(model, uri)
      let #(next, site_socket) = ensure_site_socket(next)
      let room = game_page(uri)
      #(
        Model(..next, game: room),
        effect.batch([
          effects,
          site_socket,
          effect.map(game.start(room), GameMsg),
        ]),
      )
    }
    UserMouseDownNavigation(uri) -> {
      #(model, modem.push(uri.to_string(uri), None, None))
    }
    // MENU
    ProfileMenuToggled -> {
      #(
        Model(..model, profile_menu_open: !model.profile_menu_open),
        effect.none(),
      )
    }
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

    // Messages
    NoticeCleared -> {
      #(Model(..model, notice: ""), effect.none())
    }
    // Browser Persistance
    PersistGotModel(opt:) -> {
      case opt {
        Some(PersistentModelV1(articles)) -> {
          #(
            Model(
              ..model,
              article_kv: model.article_kv
                |> sync.kv_set_data(
                  dict.from_list(
                    list.map(articles, fn(article) { #(article.id, article) }),
                  ),
                ),
            ),
            effect.none(),
          )
        }
        Some(PersistentModelV0) -> {
          #(model, effect.none())
        }
        None -> {
          #(model, effect.none())
        }
      }
    }
    ArticleGot(id, result) -> {
      case result {
        Ok(article) -> {
          let assert True = id == article.id
          let updated_articles =
            model.article_kv.data
            |> dict.insert(id, article)
          let model =
            Model(
              ..model,
              article_kv: model.article_kv |> sync.kv_set_data(updated_articles),
            )
          #(model, effect.none())
        }
        Error(err) -> {
          echo "article got error"
          echo err
          #(model, effect.none())
        }
      }
    }
    ArticleHovered(article:) -> {
      echo "article hovered"
      #(model, effect.none())
    }

    // ARTICLE DRAFT
    ArticleDraftUpdatedSlug(article, text) -> {
      case article {
        ArticleV1(
          _,
          _slug,
          _revision,
          _author,
          _tags,
          _published_at,
          _title,
          _leading,
          _subtitle,
          _content,
          draft: Some(_draft),
        ) -> {
          let updated_article =
            article.draft_update(article, fn(draft) {
              article.draft_set_slug(draft, text)
            })
          #(
            Model(
              ..model,
              article_kv: model.article_kv
                |> sync.kv_set_data(dict.insert(
                  model.article_kv.data,
                  article.id,
                  updated_article,
                )),
            ),
            effect.none(),
          )
        }
        _ -> #(model, effect.none())
      }
    }
    ArticleDraftUpdatedTitle(article, text) -> {
      let updated_article =
        article.draft_update(article, fn(draft) {
          article.draft_set_title(draft, text)
        })
      let updated_articles =
        model.article_kv.data
        |> dict.insert(article.id, updated_article)
      #(
        Model(
          ..model,
          article_kv: model.article_kv |> sync.kv_set_data(updated_articles),
        ),
        effect.none(),
      )
    }
    ArticleDraftUpdatedLeading(article, text) -> {
      let updated_article =
        article.draft_update(article, fn(draft) {
          article.draft_set_leading(draft, text)
        })
      let updated_articles =
        model.article_kv.data
        |> dict.insert(article.id, updated_article)
      #(
        Model(
          ..model,
          article_kv: model.article_kv |> sync.kv_set_data(updated_articles),
        ),
        effect.none(),
      )
    }
    ArticleDraftUpdatedSubtitle(article, text) -> {
      let updated_article =
        article.draft_update(article, fn(draft) {
          article.draft_set_subtitle(draft, text)
        })
      let updated_articles =
        model.article_kv.data
        |> dict.insert(article.id, updated_article)
      #(
        Model(
          ..model,
          article_kv: model.article_kv |> sync.kv_set_data(updated_articles),
        ),
        effect.none(),
      )
    }
    ArticleDraftUpdatedContent(article, content) -> {
      let updated_article =
        article.draft_update(article, fn(draft) {
          article.draft_set_content(draft, content)
        })
      #(
        Model(
          ..model,
          article_kv: model.article_kv
            |> sync.kv_set_data(dict.insert(
              model.article_kv.data,
              article.id,
              updated_article,
            )),
        ),
        effect.none(),
      )
    }
    // ARTICLE DRAFT DISCARD
    ArticleDraftDiscardClicked(article) -> {
      echo "article draft discard clicked"
      let updated_articles =
        model.article_kv.data
        |> dict.insert(article.id, ArticleV1(..article, draft: None))
      #(
        Model(
          ..model,
          article_kv: model.article_kv |> sync.kv_set_data(updated_articles),
        ),
        modem.push(
          page.to_uri(page.PageArticle(article, model.session))
            |> uri.to_string,
          None,
          None,
        ),
      )
    }
    // ARTICLE DRAFT SAVE
    ArticleDraftSaveClicked(article) -> {
      case article.draft {
        Some(current_draft) -> {
          let updated_article =
            ArticleV1(
              ..article,
              slug: article.draft_slug(current_draft),
              title: article.draft_title(current_draft),
              leading: article.draft_leading(current_draft),
              subtitle: article.draft_subtitle(current_draft),
              content: article.draft_content(current_draft),
              draft: Some(current_draft),
            )
          let updated_articles =
            model.article_kv.data
            |> dict.insert(article.id, updated_article)
          #(
            Model(
              ..model,
              article_kv: model.article_kv |> sync.kv_set_data(updated_articles),
            ),
            effect.batch([
              article.article_update(
                ArticleUpdateResponse(updated_article.id, _),
                updated_article,
                model.base_uri,
              ),
              modem.push(
                page.to_uri(page.PageArticle(updated_article, model.session))
                  |> uri.to_string,
                None,
                None,
              ),
            ]),
          )
        }
        None -> #(model, effect.none())
      }
    }
    ArticleUpdateResponse(id, result) -> {
      case result {
        Ok(saved_article) -> {
          let updated_articles =
            model.article_kv.data
            |> dict.insert(id, saved_article)
          #(
            Model(
              ..model,
              article_kv: model.article_kv |> sync.kv_set_data(updated_articles),
            ),
            effect.none(),
          )
        }
        Error(err) -> {
          echo "article update response error"
          echo err
          #(model, effect.none())
        }
      }
    }
    // AUTH
    AuthLoginResponse(Ok(sess)) ->
      set_session(
        Model(
          ..model,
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
    AuthLogoutClicked -> #(
      clear_profile(Model(..model, session: session.Unauthenticated)),
      session.auth_logout(AuthLogoutResponse, model.base_uri),
    )
    AuthLogoutResponse(_) -> #(model, effect.none())
    AuthCheckClicked -> #(
      model,
      session.auth_check(AuthCheckResponse, model.base_uri),
    )
    AuthCheckResponse(Ok(sess)) -> set_session(model, sess)
    AuthCheckResponse(Error(_)) -> set_session(model, session.Unauthenticated)
    AuthRefreshTimerFired -> {
      case model.session {
        session.Authenticated(_) -> #(
          model,
          session.refresh(AuthRefreshResponse, model.base_uri),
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
    // CHAT REQUEST
    ChatRequestClicked -> {
      #(
        model,
        effect.map(chat.request_chat(), fn(chat_msg) {
          case chat_msg {
            chat.ChatRequestCreated(room_id) -> ChatRequestResponse(Ok(room_id))
            chat.ChatRequestFailed(_error) ->
              ChatRequestResponse(Error(http.NetworkError))
            chat.RequestChat -> ChatRequestResponse(Error(http.NetworkError))
          }
        }),
      )
    }
    ChatRequestResponse(result) -> {
      case result {
        Ok(room_id) -> {
          let chat_route = routes.ChatRoom(room_id)
          let uri = routes.to_uri(chat_route)
          #(model, modem.push(uri.to_string(uri), None, None))
        }
        Error(_err) -> {
          #(
            Model(..model, notice: "Failed to create chat request"),
            effect.none(),
          )
        }
      }
    }
    ChatUserNameSet(name) -> {
      #(Model(..model, chat_user_name: Some(name)), effect.none())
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
          ArticleCreateResponse,
          new_article,
          model.base_uri,
        ),
      )
    }
    ArticleCreateResponse(result) -> {
      case result {
        Ok(created_article) -> {
          echo "article created successfully with id: " <> created_article.id
          // Add the new article to the local state
          let updated_articles =
            model.article_kv.data
            |> dict.insert(created_article.id, created_article)
          #(
            Model(
              ..model,
              article_kv: model.article_kv |> sync.kv_set_data(updated_articles),
            ),
            // Navigate to edit the newly created article
            modem.push(
              routes.ArticleEdit(created_article.id)
                |> routes.to_uri
                |> uri.to_string,
              None,
              None,
            ),
          )
        }
        Error(err) -> {
          echo "article creation error"
          echo err
          // TODO: Show user-friendly error message
          #(model, effect.none())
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
        effect.batch([
          article.article_delete(
            ArticleDeleteResponse(article.id, _),
            article.id,
            model.base_uri,
          ),
          modem.push(
            routes.Articles |> routes.to_uri |> uri.to_string,
            None,
            None,
          ),
        ]),
      )
    }
    ArticleDeleteCancelClicked -> {
      #(Model(..model, delete_confirmation: None), effect.none())
    }
    ArticleDeleteResponse(id, result) -> {
      case result {
        Ok(_) -> {
          let updated_articles =
            model.article_kv.data
            |> dict.delete(id)
          #(
            Model(
              ..model,
              article_kv: model.article_kv |> sync.kv_set_data(updated_articles),
            ),
            effect.none(),
          )
        }
        Error(err) -> {
          echo "article delete response error"
          echo err
          #(model, effect.none())
        }
      }
    }
    ArticlePublishClicked(article) -> {
      echo "article publish clicked"
      let updated_article = ArticleV1(..article, published_at: Some(birl.now()))
      #(
        model,
        article.article_update(
          ArticleUpdateResponse(article.id, _),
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
          ArticleUpdateResponse(article.id, _),
          ArticleV1(..article, published_at: None),
          model.base_uri,
        ),
      )
    }
    // SHORT URLS
    ShortUrlCreateClicked(short_code, target_url) -> {
      let #(is_valid, _) = url_utils.validate_target_url(target_url)
      case is_valid, model.session {
        True, session.Authenticated(_session_data) -> {
          let req =
            short_url.ShortUrlCreateRequest(
              short_code: short_code,
              target_url: target_url,
            )
          #(
            model,
            short_url.create_short_url(
              ShortUrlCreateResponse,
              model.base_uri,
              req,
            ),
          )
        }
        False, _ -> #(model, effect.none())
        _, _ -> #(model, effect.none())
      }
    }
    ShortUrlCreateResponse(result) -> {
      case result {
        Ok(short_url) -> {
          #(
            Model(
              ..model,
              short_url_kv: model.short_url_kv
                |> sync.kv_set_data(dict.insert(
                  model.short_url_kv.data,
                  short_url.id,
                  short_url,
                )),
            ),
            effect.none(),
          )
        }
        Error(err) -> {
          echo "short url create response error"
          echo err
          #(model, effect.none())
        }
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
            modem.push(
              uri.to_string(routes.to_uri(routes.UrlShortIndex)),
              None,
              None,
            ),
          )
        }
        Error(_) -> #(model, effect.none())
        // TODO: Handle error
      }
    }

    ShortUrlFormShortCodeUpdated(text) -> {
      #(Model(..model, short_url_form_short_code: text), effect.none())
    }
    ShortUrlFormTargetUrlUpdated(text) -> {
      #(Model(..model, short_url_form_target_url: text), effect.none())
    }
    ShortUrlCopyClicked(short_code) -> {
      let url = "u.jst.dev/" <> short_code
      clipboard_copy(url)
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
        Error(err) -> {
          echo "short url toggle active response error"
          echo err
          #(model, effect.none())
        }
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
      #(Model(..model, notification_form_message: message), effect.none())
    }
    NotificationSendClicked -> {
      case model.notification_form_message {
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
              notice: "Notification sent successfully!",
            ),
            effect.none(),
          )
        }
        Error(err) -> {
          #(
            Model(
              ..model,
              notification_sending: False,
              notice: "Failed to send notification: "
                <> error_string.http_error(err),
            ),
            effect.none(),
          )
        }
      }
    }
    // PROFILE
    ProfileMeGot(subject, result) -> {
      case model.route, session.subject(model.session), model.profile_user {
        routes.Profile, Some(id), Pending(_, _) if id == subject -> {
          let next = case result {
            Ok(profile) if profile.id == id ->
              Model(
                ..model,
                profile_user: rd.to_loaded(model.profile_user, profile),
                profile_form_username: profile.username,
                profile_form_email: profile.email,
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
    ProfileFormUsernameUpdated(text) -> #(
      Model(
        ..model,
        profile_form_username: text,
        profile_save: edited(model.profile_save),
      ),
      effect.none(),
    )
    ProfileFormEmailUpdated(text) -> #(
      Model(
        ..model,
        profile_form_email: text,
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
              model.profile_form_username,
              model.profile_form_email,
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
              let saved =
                user.UserFull(
                  ..profile,
                  revision: updated.revision,
                  username: updated.username,
                  email: updated.email,
                )
              Model(
                ..model,
                profile_save: Saved("Profile updated."),
                profile_user: rd.to_loaded(NotInitialized, saved),
              )
            }
            _ ->
              Model(
                ..model,
                profile_save: SaveFailed(
                  "Could not save your profile. Check the username and email and try again.",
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
    DebugToggleLocalStorage -> {
      // Fells a bit wierd to call a function just for the side-effect and not use the result.. 
      case model.debug_use_local_storage {
        True -> persist.localstorage_set(persist.model_localstorage_key, "")
        False -> {
          let persistent_model = {
            PersistentModelV1(articles: dict.values(model.article_kv.data))
          }
          persist.localstorage_set(
            persist.model_localstorage_key,
            persist.encode(persistent_model),
          )
        }
      }
      #(
        Model(..model, debug_use_local_storage: !model.debug_use_local_storage),
        effect.none(),
      )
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
    WebSocketMsg(msg) -> {
      case msg {
        ws.OnTextMessage(text) -> {
          case json.parse(from: text, using: sync.decoder_envelope()) {
            Ok(sync.Envelope("sub_msg", "time.seconds", body:)) -> {
              let sub = model.sub_time |> sync.sub_ws_text_message(body)
              #(Model(..model, sub_time: sub), effect.none())
            }
            Ok(sync.Envelope("sub_msg", "convo_message.*", body:)) -> {
              let sub =
                model.chat_message_subscription
                |> sync.sub_ws_text_message(body)
              #(Model(..model, chat_message_subscription: sub), effect.none())
            }
            Ok(sync.Envelope("kv_msg", "article", body:)) -> {
              let #(kv, effect) =
                model.article_kv |> sync.kv_ws_text_message(body)
              #(Model(..model, article_kv: kv), effect)
            }
            Ok(sync.Envelope("kv_msg", "url_short", body:)) -> {
              let #(kv, effect) =
                model.short_url_kv |> sync.kv_ws_text_message(body)
              #(Model(..model, short_url_kv: kv), effect)
            }
            Ok(sync.Envelope("kv_msg", "convo_room", body:)) -> {
              let #(kv, effect) =
                model.chat_room_kv |> sync.kv_ws_text_message(body)
              #(Model(..model, chat_room_kv: kv), effect)
            }
            Error(errors) -> {
              echo "Error parsing envelope"
              echo errors
              #(model, effect.none())
            }
            Ok(sync.Envelope(op, target, body: body)) -> {
              echo "Unknown envelope"
              echo "op: " <> op <> ", target: " <> target
              echo body
              #(model, effect.none())
            }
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
          let kv_chat_room =
            sync.KV(..model.chat_room_kv, state: sync.KVError("Invalid URL"))
          let sub_chat_message =
            sync.Subscription(
              ..model.chat_message_subscription,
              state: sync.KVError("Invalid URL"),
            )
          #(
            Model(
              ..model,
              article_kv: kv_article,
              short_url_kv: kv_short_url,
              chat_room_kv: kv_chat_room,
              chat_message_subscription: sub_chat_message,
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
          let kv_chat_room =
            sync.KV(
              ..model.chat_room_kv,
              state: sync.KVError("Binary message not supported"),
            )
          let sub_chat_message =
            sync.Subscription(
              ..model.chat_message_subscription,
              state: sync.KVError("Binary message not supported"),
            )
          #(
            Model(
              ..model,
              article_kv: kv_article,
              short_url_kv: kv_short_url,
              chat_room_kv: kv_chat_room,
              chat_message_subscription: sub_chat_message,
              sub_time: sub_time,
            ),
            effect.none(),
          )
        }
        ws.OnClose(reason) -> {
          let #(kv_article, effect) = sync.kv_ws_close(model.article_kv, reason)
          let #(kv_short_url, effect_short_url) =
            sync.kv_ws_close(model.short_url_kv, reason)
          let #(sub_time, effect_sub_time) =
            sync.sub_ws_close(model.sub_time, reason)
          let #(kv_chat_room, effect_chat_room) =
            sync.kv_ws_close(model.chat_room_kv, reason)
          let #(sub_chat_message, effect_chat_message) =
            sync.sub_ws_close(model.chat_message_subscription, reason)
          let model =
            Model(
              ..model,
              article_kv: kv_article,
              short_url_kv: kv_short_url,
              chat_room_kv: kv_chat_room,
              chat_message_subscription: sub_chat_message,
              sub_time: sub_time,
            )
          let effect =
            effect.batch([
              effect,
              effect_short_url,
              effect_sub_time,
              effect_chat_room,
              effect_chat_message,
            ])
          #(model, effect)
        }
        ws.OnOpen(w) -> {
          let #(kv_article, effect) = sync.kv_ws_open(model.article_kv, w)
          let #(kv_short_url, effect_short_url) =
            sync.kv_ws_open(model.short_url_kv, w)
          let #(sub_time, effect_sub_time) = sync.sub_ws_open(model.sub_time, w)
          let #(kv_chat_room, effect_chat_room) =
            sync.kv_ws_open(model.chat_room_kv, w)
          let #(sub_chat_message, effect_chat_message) =
            sync.sub_ws_open(model.chat_message_subscription, w)
          let model =
            Model(
              ..model,
              article_kv: kv_article,
              short_url_kv: kv_short_url,
              sub_time: sub_time,
              chat_room_kv: kv_chat_room,
              chat_message_subscription: sub_chat_message,
            )
          let effect =
            effect.batch([
              effect,
              effect_short_url,
              effect_sub_time,
              effect_chat_room,
              effect_chat_message,
            ])
          #(model, effect)
        }
      }
    }
  }
}

fn fetch_articles_model(model_effect_touple) -> #(Model, Effect(Msg)) {
  echo "fetch_articles_model called"
  let #(model, effect) = model_effect_touple

  let model =
    Model(..model, article_kv: model.article_kv |> sync.kv_set_data(dict.new()))
  let effect = effect.batch([effect])

  #(model, effect)
}

// Direct game links use their own socket. Defer the site's article, URL,
// clock, and chat subscriptions until the first non-game page.
fn ensure_site_socket(model: Model) -> #(Model, Effect(Msg)) {
  case model.site_ws_started, model.route {
    True, _ | _, routes.Games | _, routes.Hnefatafl(_) -> #(
      model,
      effect.none(),
    )
    False, _ -> #(
      Model(..model, site_ws_started: True),
      ws.init("/ws", WebSocketMsg),
    )
  }
}

fn game_page(uri: Uri) -> game.Model {
  case routes.from_uri(uri) {
    routes.Hnefatafl(id) -> game.init(id, uri.fragment)
    _ -> game.init("", None)
  }
}

fn clear_profile(model: Model) -> Model {
  Model(
    ..model,
    profile_user: NotInitialized,
    profile_form_username: "",
    profile_form_email: "",
    profile_form_old_password: "",
    profile_form_new_password: "",
    profile_form_confirm_password: "",
    profile_save: Ready,
    password_save: Ready,
  )
}

// Navigation and session restoration can finish in either order.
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
      #(Model(..model, profile_user: profile), fetch)
    }
    _ -> #(model, effect.none())
  }
}

fn set_session(model: Model, auth: Session) -> #(Model, Effect(Msg)) {
  let model = case session.subject(model.session) == session.subject(auth) {
    True -> model
    False -> clear_profile(model)
  }
  let refresh = case session.expiry(auth) {
    Some(expiry) ->
      session.schedule_refresh(AuthRefreshTimerFired, model.base_uri, expiry)
    None -> effect.none()
  }
  let #(model, fetch) = load_profile(Model(..model, session: auth))
  #(model, effect.batch([refresh, fetch]))
}

fn update_navigation(model: Model, uri: Uri) -> #(Model, Effect(Msg)) {
  let route = routes.from_uri(uri)
  let model = case model.route, route {
    routes.Profile, routes.Profile -> model
    routes.Profile, _ -> clear_profile(model)
    _, _ -> model
  }
  let model = Model(..model, profile_menu_open: False)
  case route {
    routes.ArticleEdit(id) ->
      case model.article_kv.data |> dict.get(id) {
        Ok(article) -> {
          case article.draft {
            Some(_) -> #(Model(..model, route:), effect.none())
            None -> {
              let #(updated_article, _draft) = article.with_draft(article)
              let updated_articles =
                model.article_kv.data |> dict.insert(id, updated_article)
              #(
                Model(
                  ..model,
                  route:,
                  article_kv: model.article_kv
                    |> sync.kv_set_data(updated_articles),
                ),
                effect.none(),
              )
            }
          }
        }
        Error(Nil) -> {
          #(Model(..model, route:), effect.none())
        }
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
  let content: List(Element(Msg)) = case page {
    page.Loading(_) -> view_loading()
    page.PageIndex -> index.view(UserMouseDownNavigation)
    page.PageGames -> [element.map(hnefatafl.games(), GameMsg)]
    page.PageHnefatafl(_) -> [element.map(hnefatafl.view(model.game), GameMsg)]
    page.PageArticleList(_, _, session) ->
      article_list.view(model.article_kv, session, ArticleCreateClicked)
    page.PageArticle(article, session) ->
      view_article.view_article_page(
        article,
        session,
        UserMouseDownNavigation,
        ArticlePublishClicked,
        ArticleUnpublishClicked,
        ArticleDeleteClicked,
        ArticleDeleteConfirmClicked,
        fn() { ArticleDeleteCancelClicked },
        model.delete_confirmation,
      )
    page.PageArticleEdit(article, _) -> view_article_edit(model, article)
    page.PageError(error) -> {
      case error {
        page.ArticleNotFound(slug, _) ->
          view_article.view_article_not_found(slug)
        page.ArticleEditNotFound(id) ->
          view_article_edit_not_found(model.article_kv.data, id)
        page.HttpError(error, _) -> [view_error(error_string.http_error(error))]
        page.AuthenticationRequired(action) -> [
          view_error("Authentication required: " <> action),
        ]
        page.Other(msg) -> [view_error(msg)]
      }
    }
    page.PageAbout -> about.view()
    page.PageUrlShortIndex(kv_url) ->
      url_index.view(
        kv_url:,
        callbacks: url_list.Callbacks(
          ShortUrlCopyClicked,
          ShortUrlToggleActiveClicked,
          ShortUrlToggleExpanded,
          ShortUrlDeleteClicked,
          ShortUrlDeleteConfirmClicked,
          fn() { ShortUrlDeleteCancelClicked },
        ),
        expanded_urls: model.expanded_urls,
        delete_confirmation: model.delete_confirmation,
        copy_feedback: model.copy_feedback,
      )
    page.PageUrlShortInfo(short, _) -> view_url_info_page(model, short.id)
    page.PageDjotDemo(_, content) -> view_djot_demo(content)
    page.PageUiComponents -> view_ui_components()
    page.PageChatIndex ->
      chat_index.view(
        model.chat_room_kv,
        UserMouseDownNavigation,
        ChatRequestClicked,
      )
    page.PageChatRoom(room_id) ->
      chat_room.view(
        room_id,
        model.chat_message_subscription,
        model.chat_user_name,
        ChatUserNameSet,
      )
    page.PageNotifications -> view_notifications(model)
    page.PageProfile(_) -> view_profile(model)
    page.PageDebug ->
      page_debug.view(
        model.session,
        model.article_kv,
        model.short_url_kv,
        model.sub_time,
        model.chat_room_kv,
        model.chat_message_subscription,
      )
    page.PageNotFound(uri) -> view_not_found(uri)
  }
  // The board and trace waterfall use the available width on large screens.
  let layout = case page {
    page.PageHnefatafl(_) -> "hf-game py-4"
    page.PageDebug -> page_debug.layout(model.session)
    _ -> "max-w-screen-md py-6 sm:py-8 md:py-10"
  }
  html.div(
    [
      attr.class(
        "min-h-screen bg-zinc-900 text-zinc-100 selection:bg-pink-700 selection:text-zinc-100",
      ),
    ],
    [
      view_header(model),
      html.main(
        [attr.class("mx-auto px-4 sm:px-6 md:px-10 " <> layout)],
        content,
      ),
      view_modals(model),
    ],
  )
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
  case model.profile_user, model.profile_save {
    _, Saving -> ui.ButtonStatePending
    Loaded(profile, _, _), _
      if model.profile_form_username != ""
      && model.profile_form_email != ""
      && {
        profile.username != model.profile_form_username
        || profile.email != model.profile_form_email
      }
    -> ui.ButtonStateNormal
    _, _ -> ui.ButtonStateDisabled
  }
}

fn password_save_state(model: Model) -> ui.ButtonState {
  case model.password_save {
    Saving -> ui.ButtonStatePending
    _
      if model.profile_form_new_password != ""
      && model.profile_form_old_password != ""
      && model.profile_form_new_password == model.profile_form_confirm_password
    -> ui.ButtonStateNormal
    _ -> ui.ButtonStateDisabled
  }
}

fn view_profile(model: Model) -> List(Element(Msg)) {
  let header =
    ui.page_header(
      "Your Profile",
      Some("Update your personal information and change password"),
    )
  let content = case model.profile_user {
    NotInitialized | Pending(_, _) -> [
      ui.loading_state("Loading profile", None, ui.ColorTeal),
    ]
    Errored(_, _) -> [
      ui.error_state(
        ui.ErrorGeneric,
        "Failed to load profile",
        "Please try again",
        Some(UserNavigatedTo(routes.to_uri(routes.Profile))),
      ),
    ]
    Loaded(_user_full, _, _) -> [
      ui.card("profile", [
        html.h3([attr.class("text-lg text-pink-700 font-light mb-4")], [
          html.text("Profile Information"),
        ]),
        html.div([attr.class("space-y-4 max-w-xl")], [
          ui.form_input(
            "Username",
            model.profile_form_username,
            "Your username",
            "text",
            True,
            None,
            ProfileFormUsernameUpdated,
          ),
          ui.form_input(
            "Email",
            model.profile_form_email,
            "you@example.com",
            "email",
            True,
            None,
            ProfileFormEmailUpdated,
          ),
          html.div([attr.class("flex gap-3")], [
            ui.button_on_click(
              case model.profile_save {
                Saving -> "Saving…"
                _ -> "Save Changes"
              },
              ui.ColorTeal,
              profile_save_state(model),
              ProfileSaveClicked,
            ),
          ]),
          save_feedback(model.profile_save),
        ]),
      ]),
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
          ui.form_input(
            "New Password",
            model.profile_form_new_password,
            "New password",
            "password",
            False,
            None,
            ProfileFormNewPasswordUpdated,
          ),
          ui.form_input(
            "Confirm Password",
            model.profile_form_confirm_password,
            "Confirm new password",
            "password",
            False,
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
          html.div([attr.class("text-sm text-zinc-400")], [
            html.text("Leave blank to keep your current password."),
          ]),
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
      ]),
    ]
  }
  [header, ..content]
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
  html.div([], [
    ui.modal_backdrop(LoginFormToggled),
    ui.modal(
      "Sign In",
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
        ui.button("Cancel", ui.ColorRed, ui.ButtonStateNormal, LoginFormToggled),
        ui.login_button(login_button_state(model), LoginFormSubmitted),
      ],
      LoginFormToggled,
    ),
  ])
}

// VIEW HEADER ----------------------------------------------------------------

fn view_logo() -> Element(Msg) {
  icon.view([attr.class("h-8 w-auto text-pink-700")], icon.Logo)
}

fn view_header(model: Model) -> Element(Msg) {
  let top_nav_attributes_small = [
    attr.class(
      "block w-full text-left px-4 py-2 text-sm text-zinc-400 hover:text-teal-300 hover:bg-teal-800/20 transition-colors cursor-pointer",
    ),
  ]
  html.nav(
    [attr.class("py-2 border-b bg-zinc-800 border-pink-700 font-mono relative")],
    [
      html.div(
        [
          attr.class(
            "flex justify-between px-4 sm:px-6 md:px-10 items-center max-w-screen-md mx-auto",
          ),
        ],
        [
          html.div([], [
            view_internal_link(page.to_uri(page.PageIndex), [view_logo()]),
          ]),
          html.div([attr.class("flex items-center space-x-8")], [
            // Desktop navigation
            html.ul(
              [attr.class("hidden md:flex space-x-8 pr-2")],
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
                    label: "URLs",
                    attributes: [],
                  ),
                  view_header_link(
                    target: routes.Notifications,
                    current: model.route,
                    label: "Push",
                    attributes: [],
                  ),
                ],
                case model.session {
                  session.Authenticated(_) -> []
                  _ -> []
                },
              ]),
            ),
            // Hamburger menu for auth actions
            html.div([attr.class("relative")], [
              html.button(
                [
                  attr.class(
                    "px-4 py-2 bg-zinc-800 hover:bg-teal-500/10 transition-colors duration-200",
                  ),
                  mouse.on_mouse_down_no_right(ProfileMenuToggled),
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
                        "absolute right-0 mt-2 w-48 shadow-lg bg-zinc-800 border border-l-2 border-zinc-700  z-50",
                      ),
                    ],
                    [
                      html.div([attr.class("py-1")], [
                        // mobile nav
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
                              label: "URLs",
                              attributes: top_nav_attributes_small,
                            ),
                            view_header_link(
                              target: routes.Notifications,
                              current: model.route,
                              label: "Push",
                              attributes: top_nav_attributes_small,
                            ),
                          ],
                        ),
                        html.ul(
                          [],
                          list.flatten([
                            [
                              view_header_link(
                                target: routes.UiComponents,
                                current: model.route,
                                label: "UI",
                                attributes: top_nav_attributes_small,
                              ),
                              view_header_link(
                                target: routes.Debug,
                                current: model.route,
                                label: "Debug",
                                attributes: top_nav_attributes_small,
                              ),
                            ],
                            case session.permission_any(model.session, [
                              "users.manage", "users.invite", "roles.manage",
                            ]) {
                              True -> [
                                html.li([], [
                                  html.a([
                                    attr.href("/admin/users"),
                                    attr.class("block px-4 py-2 text-teal-300 hover:underline"),
                                    // This page is served by Go outside Modem.
                                    event.on("click", fn(click) {
                                      event.stop_propagation(click)
                                      Error([])
                                    }),
                                  ], [html.text("Users & roles")]),
                                ]),
                              ]
                              False -> []
                            },
                            case model.session {
                              session.Unauthenticated -> [
                                html.li([], [
                                  ui.button_menu(
                                    "Login",
                                    ui.ColorTeal,
                                    ui.ButtonStateNormal,
                                    ProfileMenuAction(LoginFormToggled),
                                  ),
                                ]),
                              ]
                              session.Pending -> [
                                html.li([], [
                                  ui.button_menu(
                                    "Login",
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
                                  ui.button_menu(
                                    "Profile",
                                    ui.ColorTeal,
                                    ui.ButtonStateNormal,
                                    ProfileMenuAction(
                                      UserNavigatedTo(routes.to_uri(
                                        routes.Profile,
                                      )),
                                    ),
                                  ),
                                  ui.button_menu(
                                    "Logout",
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
      mouse.on_mouse_down_no_right(UserMouseDownNavigation(to |> routes.to_uri)),
    ]),
    [view_internal_link(to |> routes.to_uri, [html.text(text)])],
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
          fn(_uri) { NoOp },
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
        event.on_input(ArticleDraftUpdatedSlug(article, _)),
      ]),
    ]),
    view_article_edit_input(
      "Title",
      ArticleEditInputTypeTitle,
      article.draft_title(draft),
      ArticleDraftUpdatedTitle(article, _),
      article.slug,
    ),
    view_article_edit_input(
      "Subtitle",
      ArticleEditInputTypeSubtitle,
      article.draft_subtitle(draft),
      ArticleDraftUpdatedSubtitle(article, _),
      article.slug,
    ),
    // Leading as textarea
    html.div([attr.class("mb-4")], [
      html.label([attr.class("block text-sm font-medium text-zinc-400 mb-1")], [
        html.text("Leading"),
      ]),
      html.textarea(
        [
          attr.class(
            "w-full h-20 sm:h-24 bg-zinc-800 border border-zinc-600 rounded-md p-3 sm:p-2 font-bold text-zinc-100 resize-none focus:border-pink-700 focus:ring-1 focus:ring-pink-700 focus:outline-none transition-colors duration-200",
          ),
          attr.value(article.draft_leading(draft)),
          attr.id("edit-" <> article.slug <> "-" <> "Leading"),
          event.on_input(ArticleDraftUpdatedLeading(article, _)),
          attr.placeholder("Write a compelling leading paragraph..."),
        ],
        article.draft_leading(draft),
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
          event.on_input(ArticleDraftUpdatedContent(article, _)),
          attr.placeholder("Write your article content in Djot format..."),
        ],
        article.draft_content(draft),
      ),
    ]),
    // Action buttons
    html.div([attr.class("flex justify-between gap-4")], [
      // Article actions (left side)
      view_article_actions(article, session.Unauthenticated),
      // Draft actions (right side)  
      html.div([attr.class("flex gap-4")], [
        html.button(
          [
            attr.class(
              "px-4 py-2 bg-zinc-700 text-zinc-300 rounded-md hover:bg-zinc-600 transition-colors duration-200",
            ),
            mouse.on_mouse_down_no_right(ArticleDraftDiscardClicked(article)),
            attr.disabled(article.draft_is_saving(draft)),
          ],
          [html.text("Discard Changes")],
        ),
        html.button(
          [
            attr.class(
              "px-4 py-2 bg-teal-700 text-white rounded-md hover:bg-teal-600 transition-colors duration-200",
            ),
            mouse.on_mouse_down_no_right(ArticleDraftSaveClicked(article)),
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

fn view_article_edit_not_found(
  _available_articles: Dict(String, Article),
  id: String,
) -> List(Element(Msg)) {
  [
    ui.page_title("Article not found", id),
    ui.simple_paragraph("The article you are looking for does not exist."),
  ]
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

// removed old URL index helpers; page views now in page/url_index_view.gleam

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

fn view_url_info_page(model: Model, short_code: String) -> List(Element(Msg)) {
  case model.short_url_kv.data |> dict.get(short_code) {
    Ok(url) -> {
      [
        view_title("URL Info", "url-info"),
        html.div(
          [attr.class("mt-8 p-6 bg-zinc-800 rounded-lg border border-zinc-700")],
          [
            html.h3([attr.class("text-lg text-pink-700 font-light mb-4")], [
              html.text("URL Details"),
            ]),
            html.div([attr.class("space-y-4 text-zinc-300")], [
              html.div([attr.class("flex justify-between items-center")], [
                html.span([attr.class("text-zinc-500")], [
                  html.text("Short Code:"),
                ]),
                html.span([attr.class("font-mono text-pink-700")], [
                  html.text(url.short_code),
                ]),
              ]),
              html.div([attr.class("flex justify-between items-center")], [
                html.span([attr.class("text-zinc-500")], [
                  html.text("Target URL:"),
                ]),
                html.span([attr.class("break-all")], [html.text(url.target_url)]),
              ]),
              html.div([attr.class("flex justify-between items-center")], [
                html.span([attr.class("text-zinc-500")], [
                  html.text("Created By:"),
                ]),
                html.span([], [html.text(url.created_by)]),
              ]),
              html.div([attr.class("flex justify-between items-center")], [
                html.span([attr.class("text-zinc-500")], [html.text("Created:")]),
                html.span([], [
                  html.text(
                    birl.from_unix(url.created_at)
                    |> birl.to_naive_date_string,
                  ),
                ]),
              ]),
              html.div([attr.class("flex justify-between items-center")], [
                html.span([attr.class("text-zinc-500")], [html.text("Updated:")]),
                html.span([], [
                  html.text(
                    birl.from_unix(url.updated_at)
                    |> birl.to_naive_date_string,
                  ),
                ]),
              ]),
              html.div([attr.class("flex justify-between items-center")], [
                html.span([attr.class("text-zinc-500")], [
                  html.text("Access Count:"),
                ]),
                html.span([], [html.text(int.to_string(url.access_count))]),
              ]),
              html.div([attr.class("flex justify-between items-center")], [
                html.span([attr.class("text-zinc-500")], [html.text("Status:")]),
                case url.is_active {
                  True -> {
                    html.span([attr.class("text-green-400")], [
                      html.text("Active"),
                    ])
                  }
                  False -> {
                    html.span([attr.class("text-red-400")], [
                      html.text("Inactive"),
                    ])
                  }
                },
              ]),
            ]),
            html.div([attr.class("mt-6 flex gap-4")], [
              ui.button(
                "Back to URLs",
                ui.ColorTeal,
                ui.ButtonStateNormal,
                UserMouseDownNavigation(routes.to_uri(routes.UrlShortIndex)),
              ),
              ui.button(
                case model.copy_feedback == Some(url.short_code) {
                  True -> "Copied!"
                  False -> "Copy URL"
                },
                ui.ColorTeal,
                ui.ButtonStateNormal,
                ShortUrlCopyClicked(url.short_code),
              ),
              ui.button(
                case url.is_active {
                  True -> "Deactivate"
                  False -> "Activate"
                },
                case url.is_active {
                  True -> ui.ColorOrange
                  False -> ui.ColorTeal
                },
                ui.ButtonStateNormal,
                ShortUrlToggleActiveClicked(url.id, url.is_active),
              ),
              ui.button(
                "Delete URL",
                ui.ColorRed,
                ui.ButtonStateNormal,
                ShortUrlDeleteClicked(url.id),
              ),
            ]),
          ],
        ),
      ]
    }
    Error(Nil) -> [
      view_title("URL Info", "url-info"),
      ui.simple_paragraph("Loading URL information..."),
    ]
  }
}

fn view_not_found(requested_uri: Uri) -> List(Element(Msg)) {
  [
    view_title("404 - Page Not Found", "not-found"),
    view_subtitle("The page you're looking for doesn't exist.", "not-found"),
    ui.simple_paragraph(
      "The page at " <> uri.to_string(requested_uri) <> " could not be found.",
    ),
  ]
}

// VIEW HELPERS ----------------------------------------------------------------

// removed: moved to partials/article_partials.gleam

// removed: moved to partials/article_partials.gleam

// removed: moved to partials/article_partials.gleam

fn view_article_actions(
  article: Article,
  session: session.Session,
) -> Element(Msg) {
  // Determine permissions
  let can_edit = article.can_edit(article, session)
  let can_publish = article.can_publish(article, session)
  let can_delete = article.can_delete(article, session)

  html.div([attr.class("flex justify-start h-10")], [
    case can_edit {
      True ->
        html.button(
          [
            attr.class(
              "text-gray-500 pe-4 text-underline pb-2 hover:text-teal-300 hover:border-teal-300 border-b border-zinc-700",
            ),
            mouse.on_mouse_down_no_right(
              UserMouseDownNavigation(
                routes.to_uri(routes.ArticleEdit(article.id)),
              ),
            ),
          ],
          [html.text("Edit")],
        )
      False -> element.none()
    },
    case can_publish && { article.published_at == None } {
      True ->
        html.button(
          [
            attr.class(
              "text-gray-500 pe-4 text-underline pb-2 hover:text-green-300 hover:border-green-300 border-b border-zinc-700",
            ),
            mouse.on_mouse_down_no_right(ArticlePublishClicked(article)),
          ],
          [html.text("Publish")],
        )
      False -> element.none()
    },
    case can_publish && { article.published_at != None } {
      True ->
        html.button(
          [
            attr.class(
              "text-gray-500 pe-4 text-underline pb-2 hover:text-yellow-300 hover:border-yellow-300 border-b border-zinc-700",
            ),
            mouse.on_mouse_down_no_right(ArticleUnpublishClicked(article)),
          ],
          [html.text("Unpublish")],
        )
      False -> element.none()
    },
    case can_delete {
      True ->
        html.button(
          [
            attr.class(
              "text-gray-500 pe-4 text-underline pb-2 hover:text-red-400 hover:border-red-400 border-b border-zinc-700",
            ),
            mouse.on_mouse_down_no_right(ArticleDeleteClicked(article)),
          ],
          [html.text("Delete")],
        )
      False -> element.none()
    },
  ])
}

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

fn view_internal_link(uri: Uri, content: List(Element(Msg))) -> Element(Msg) {
  html.a(
    [
      attr.class(""),
      attr.href(uri.to_string(uri)),
      mouse.on_mouse_down_no_right(UserMouseDownNavigation(uri)),
    ],
    content,
  )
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

fn view_ui_components() -> List(Element(Msg)) {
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
            ui.button(
              "Normal",
              ui.ColorNeutral,
              ui.ButtonStateNormal,
              UserNavigatedTo(routes.to_uri(routes.UiComponents)),
            ),
            ui.button(
              "Pending",
              ui.ColorNeutral,
              ui.ButtonStatePending,
              UserNavigatedTo(routes.to_uri(routes.UiComponents)),
            ),
            ui.button(
              "Disabled",
              ui.ColorNeutral,
              ui.ButtonStateDisabled,
              UserNavigatedTo(routes.to_uri(routes.UiComponents)),
            ),
          ]),
        ]),
        // Pink Variant - All States
        html.div([attr.class("mb-6")], [
          html.h4([attr.class("text-md font-medium text-pink-400 mb-3")], [
            html.text("Pink"),
          ]),
          html.div([attr.class("flex flex-wrap gap-3")], [
            ui.button(
              "Normal",
              ui.ColorPink,
              ui.ButtonStateNormal,
              UserNavigatedTo(routes.to_uri(routes.UiComponents)),
            ),
            ui.button(
              "Pending",
              ui.ColorPink,
              ui.ButtonStatePending,
              UserNavigatedTo(routes.to_uri(routes.UiComponents)),
            ),
            ui.button(
              "Disabled",
              ui.ColorPink,
              ui.ButtonStateDisabled,
              UserNavigatedTo(routes.to_uri(routes.UiComponents)),
            ),
          ]),
        ]),
        // Teal Variant - All States
        html.div([attr.class("mb-6")], [
          html.h4([attr.class("text-md font-medium text-teal-400 mb-3")], [
            html.text("Teal"),
          ]),
          html.div([attr.class("flex flex-wrap gap-3")], [
            ui.button(
              "Normal",
              ui.ColorTeal,
              ui.ButtonStateNormal,
              UserNavigatedTo(routes.to_uri(routes.UiComponents)),
            ),
            ui.button(
              "Pending",
              ui.ColorTeal,
              ui.ButtonStatePending,
              UserNavigatedTo(routes.to_uri(routes.UiComponents)),
            ),
            ui.button(
              "Disabled",
              ui.ColorTeal,
              ui.ButtonStateDisabled,
              UserNavigatedTo(routes.to_uri(routes.UiComponents)),
            ),
          ]),
        ]),
        // Orange Variant - All States
        html.div([attr.class("mb-6")], [
          html.h4([attr.class("text-md font-medium text-orange-400 mb-3")], [
            html.text("Orange"),
          ]),
          html.div([attr.class("flex flex-wrap gap-3")], [
            ui.button(
              "Normal",
              ui.ColorOrange,
              ui.ButtonStateNormal,
              UserNavigatedTo(routes.to_uri(routes.UiComponents)),
            ),
            ui.button(
              "Pending",
              ui.ColorOrange,
              ui.ButtonStatePending,
              UserNavigatedTo(routes.to_uri(routes.UiComponents)),
            ),
            ui.button(
              "Disabled",
              ui.ColorOrange,
              ui.ButtonStateDisabled,
              UserNavigatedTo(routes.to_uri(routes.UiComponents)),
            ),
          ]),
        ]),
        // Red Variant - All States
        html.div([attr.class("mb-6")], [
          html.h4([attr.class("text-md font-medium text-red-400 mb-3")], [
            html.text("Red"),
          ]),
          html.div([attr.class("flex flex-wrap gap-3")], [
            ui.button(
              "Normal",
              ui.ColorRed,
              ui.ButtonStateNormal,
              UserNavigatedTo(routes.to_uri(routes.UiComponents)),
            ),
            ui.button(
              "Pending",
              ui.ColorRed,
              ui.ButtonStatePending,
              UserNavigatedTo(routes.to_uri(routes.UiComponents)),
            ),
            ui.button(
              "Disabled",
              ui.ColorRed,
              ui.ButtonStateDisabled,
              UserNavigatedTo(routes.to_uri(routes.UiComponents)),
            ),
          ]),
        ]),
        // Green Variant - All States
        html.div([attr.class("mb-6")], [
          html.h4([attr.class("text-md font-medium text-green-400 mb-3")], [
            html.text("Green"),
          ]),
          html.div([attr.class("flex flex-wrap gap-3")], [
            ui.button(
              "Normal",
              ui.ColorGreen,
              ui.ButtonStateNormal,
              UserNavigatedTo(routes.to_uri(routes.UiComponents)),
            ),
            ui.button(
              "Pending",
              ui.ColorGreen,
              ui.ButtonStatePending,
              UserNavigatedTo(routes.to_uri(routes.UiComponents)),
            ),
            ui.button(
              "Disabled",
              ui.ColorGreen,
              ui.ButtonStateDisabled,
              UserNavigatedTo(routes.to_uri(routes.UiComponents)),
            ),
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
    // Form Components Section
    html.section([attr.class("space-y-6")], [
      ui.card_with_title("form-components", "Form Components", [
        html.h3([attr.class("text-lg font-medium text-zinc-100 mb-4")], [
          html.text("Input Fields"),
        ]),
        html.div([attr.class("max-w-md space-y-6")], [
          ui.form_input(
            "Email",
            "user@example.com",
            "Enter your email",
            "email",
            True,
            None,
            fn(_) { UserNavigatedTo(routes.to_uri(routes.UiComponents)) },
          ),
          ui.form_input(
            "Error State",
            "",
            "This field has an error",
            "text",
            True,
            Some("This field is required"),
            fn(_) { UserNavigatedTo(routes.to_uri(routes.UiComponents)) },
          ),
          ui.form_textarea(
            "Description",
            "Sample content",
            "Enter description",
            "h-32",
            False,
            None,
            fn(_) { UserNavigatedTo(routes.to_uri(routes.UiComponents)) },
          ),
        ]),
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
        ]),
        html.h3([attr.class("text-lg font-medium text-zinc-100 mb-4")], [
          html.text("Notices"),
        ]),
        html.div([attr.class("space-y-4")], [
          ui.notice(
            "Neutral message",
            ui.ColorNeutral,
            True,
            Some(UserNavigatedTo(routes.to_uri(routes.UiComponents))),
          ),
          ui.notice(
            "Success message",
            ui.ColorGreen,
            True,
            Some(UserNavigatedTo(routes.to_uri(routes.UiComponents))),
          ),
          ui.notice(
            "Warning message",
            ui.ColorOrange,
            True,
            Some(UserNavigatedTo(routes.to_uri(routes.UiComponents))),
          ),
          ui.notice(
            "Error message",
            ui.ColorRed,
            True,
            Some(UserNavigatedTo(routes.to_uri(routes.UiComponents))),
          ),
          ui.notice(
            "Info message",
            ui.ColorTeal,
            True,
            Some(UserNavigatedTo(routes.to_uri(routes.UiComponents))),
          ),
          ui.notice("Primary message", ui.ColorPink, False, None),
        ]),
      ]),
    ]),
    // Error States Section
    html.section([attr.class("space-y-6")], [
      ui.card_with_title("error-states", "Error States", [
        html.div([attr.class("space-y-8")], [
          ui.error_state(
            ui.ErrorNetwork,
            "Network Error",
            "Failed to connect to server",
            Some(UserNavigatedTo(routes.to_uri(routes.UiComponents))),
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
            Some(UserNavigatedTo(routes.to_uri(routes.UiComponents))),
          ),
          ui.error_state(
            ui.ErrorGeneric,
            "Something Went Wrong",
            "An unexpected error occurred",
            Some(UserNavigatedTo(routes.to_uri(routes.UiComponents))),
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
          ui.button(
            "Open Modal",
            ui.ColorTeal,
            ui.ButtonStateNormal,
            UserNavigatedTo(routes.to_uri(routes.UiComponents)),
          ),
          html.p([attr.class("text-zinc-400 text-sm")], [
            html.text("Click the button above to see a modal in action."),
          ]),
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
          Some(ui.button(
            "Create New",
            ui.ColorTeal,
            ui.ButtonStateNormal,
            UserNavigatedTo(routes.to_uri(routes.UiComponents)),
          )),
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
        ui.page_title("Simple Page Title", "simple-page-title"),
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
            ui.link_primary(
              "primary link",
              UserNavigatedTo(routes.to_uri(routes.UiComponents)),
            ),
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

fn view_notifications(model: Model) -> List(Element(Msg)) {
  [
    ui.page_title("Push notifications", "title-notifications"),
    ui.card_with_title(
      key: "want-to-get-in-touch",
      title: "Want to get in touch?",
      content: [
        ui.simple_paragraph(
          "You can send push notifications to my phone. I trust you, whoever you are to be respectfull. I am looking forward to hearing from you all!",
        ),
        ui.simple_paragraph(
          "(please note that I have no way of knowing who you are so if you want me to get back to you, please include a way to contact you)",
        ),
        html.div([attr.class("h-16")], []),
        view_notification_form(model),
      ],
    ),
  ]
}

fn view_notification_form(model: Model) -> Element(Msg) {
  html.div([attr.class("space-y-4")], [
    ui.form_textarea(
      label: "Message",
      value: model.notification_form_message,
      placeholder: "Enter notification message",
      height_class: "h-32",
      required: True,
      error: None,
      oninput: NotificationFormMessageUpdated,
    ),
    html.div([attr.class("ml-auto w-max")], [
      ui.button(
        case model.notification_sending {
          True -> "Sending..."
          False -> "Send Notification"
        },
        ui.ColorTeal,
        case model.notification_sending, model.notification_form_message == "" {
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
  let app = lustre.application(init, update_with_localstorage, view)
  let assert Ok(_) = lustre.start(app, "#app", Nil)

  Nil
}

fn init(_) -> #(Model, Effect(Msg)) {
  // if this failes we have no app to run..
  let uri = case modem.initial_uri() {
    Ok(u) -> u
    Error(_) -> routes.to_uri(routes.Index)
  }

  // let local_storage_effect =
  //   persist.localstorage_get(
  //     persist.model_localstorage_key,
  //     persist.decoder(),
  //     GotLocalModelResult,
  //   )
  // let #(rt_model, rt_init) = realtime.init("/ws")

  let base_model =
    Model(
      route: routes.from_uri(uri),
      game: game_page(uri),
      session: session.Pending,
      short_url_form_short_code: "",
      short_url_form_target_url: "",
      base_uri: uri,
      djot_demo_content: initial_djot,
      edit_view_mode: EditViewModeEdit,
      profile_menu_open: False,
      notice: "",
      debug_use_local_storage: False,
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
      profile_form_username: "",
      profile_form_email: "",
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
      chat_room_kv: sync.kv_new(
        id: "chat_room_kv",
        bucket: "convo_room",
        filter: None,
        encoder_key: json.string,
        encoder_value: chat.room_encoder,
        decoder_key: decode.string,
        decoder_value: chat.room_decoder(),
        start_revision: 0,
      ),
      chat_message_subscription: sync.sub_new(
        id: "chat_message_subscription",
        subject: "convo_message.*",
        encoder_value: chat.message_encoder,
        decoder_value: chat.message_decoder(),
        start_revision: 0,
      ),
      chat_user_name: None,
      sub_time: sync.sub_new(
        id: "sub_time",
        subject: "time.seconds",
        encoder_value: chat.encoder_time_msg,
        decoder_value: chat.decoder_time_msg(),
        start_revision: 0,
      ),
    )
  let #(model, site_socket) = ensure_site_socket(base_model)
  // let model = recompute_bindings_for_current_page(base_model)
  // Connect debug websocket
  let effect_modem =
    modem.init(fn(uri) {
      uri
      |> UserNavigatedTo
    })

  // let #(model_nav, effect_nav) = update_navigation(model, uri)

  // Set up global keyboard listener

  // let subscribe_time =
  //   effect.from(fn(dispatch) {
  //     dispatch(RealtimeMsg(realtime.subscribe("time.seconds")))
  //   })

  // let subscribe_article_kv =
  //   effect.from(fn(dispatch) {
  //     dispatch(RealtimeMsg(realtime.kv_subscribe("article")))
  //   })

  // let request_article_list =
  //   effect.from(fn(dispatch) { dispatch(RealtimeMsg(realtime.article_list())) })

  #(
    model,
    effect.batch([
      effect_modem,
      effect.map(game.start(model.game), GameMsg),
      site_socket,
      // local_storage_effect,
      // effect_nav,
      session.auth_check(AuthCheckResponse, model.base_uri),
      // subscribe_time,
      // subscribe_article_kv,
      // request_article_list,
      // key.setup(
      //   should_prevent_keydown(model.chords_available),
      //   KeyboardDown,
      //   KeyboardUp,
      // ),
      window_events.setup(WindowUnfocused),
      // effect.map(rt_init, RealtimeMsg),
    ]),
  )
}
