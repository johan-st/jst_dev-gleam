import article.{type Article}
import gleam/dict
import gleam/list
import gleam/option.{type Option}
import gleam/uri.{type Uri}
import routes.{type Route}
import session.{type Session}
import sync
import utils/http.{type HttpError}
import utils/short_url.{type ShortUrl}

/// The `Page` ADT encapsulates all views/screens in the app.
///
/// - Resolves a route against the session and loaded data for rendering.
/// - Drives rendering: consumed by `page/*_view` modules to render UI.
/// - Carries per-view state such as `Session`, `Article`, loading and error info.
/// - Add new screens by introducing new `Page` constructors.
pub type Page {
  Loading(Route)

  // Home/Index page
  PageIndex
  PageGames
  PageGrid
  PageHnefatafl(room: String, tab: routes.GameTab)

  // Article-related page
  PageArticle(article: Article, session: Session)
  PageArticleEdit(
    article: Article,
    session_authenticated: session.SessionAuthenticated,
  )
  PageArticleList(in_sync: Bool, articles: List(Article), session: Session)

  // Url Shortener page
  PageUrlShortIndex(kv_short_urls: sync.KV(String, ShortUrl))
  PageUrlShortInfo(
    short_url: ShortUrl,
    session_authenticated: session.SessionAuthenticated,
  )

  // UI Components showcase
  PageUiComponents(tab: routes.ExampleTab)

  // Chat
  PageChatIndex
  PageChatRoom(room_id: String)

  // Notifications
  PageNotifications(tab: routes.ContactTab)

  // Profile
  PageProfile(session_authenticated: session.SessionAuthenticated)
  PageAccess(tab: String)
  PageJoin

  // Debug
  PageDebug(query: Option(String))
  PageDashboard(query: Option(String))

  // Error states  
  PageError(error: PageError)

  // Static page
  PageAbout
  PageNotFound(requested_uri: Uri)
  PageDjotDemo(session_authenticated: session.SessionAuthenticated)
}

// Consolidated error types
pub type PageError {
  ArticleNotFound(slug: String, available_slugs: List(String))
  ArticleEditNotFound(id: String)
  HttpError(error: HttpError, context: String)
  AuthenticationRequired(route: Route, attempted_action: String)
  Other(msg: String)
}

/// Resolve the current route without changing the address during loading or sign-in.
pub fn from_route(
  loading _loading: Bool,
  route route: Route,
  session session: Session,
  articles articles: sync.KV(String, Article),
  kv_url kv_url: sync.KV(String, ShortUrl),
) -> Page {
  case route {
    routes.Index -> PageIndex
    routes.Games -> PageGames
    routes.Grid -> PageGrid
    routes.Hnefatafl -> PageHnefatafl("", routes.GameLog)
    routes.GameRoom(id, tab, _) -> PageHnefatafl(id, tab)
    routes.Articles -> {
      case articles.state {
        sync.NotInitialized | sync.Connecting | sync.CatchingUp ->
          PageArticleList(False, dict.values(articles.data), session)
        sync.InSync -> {
          let articles_list = articles.data |> dict.values()
          PageArticleList(True, articles_list, session)
        }
        sync.KVError(error) -> PageError(Other(error))
      }
    }
    routes.Article(slug) -> {
      // Search through all articles to find the one with matching slug
      let articles_list = articles.data |> dict.values()
      case find_article_by_slug(articles_list, slug) {
        Ok(article) -> PageArticle(article, session)
        Error(_) ->
          case articles.state {
            sync.InSync ->
              PageError(ArticleNotFound(slug, dict.keys(articles.data)))
            sync.KVError(error) -> PageError(Other(error))
            _ -> Loading(route)
          }
      }
    }
    routes.ArticleEdit(id) -> {
      use auth <- signed_in(session, route, "edit this article")
      case dict.get(articles.data, id) {
        Ok(article) -> {
          // Direct links can receive their first article after navigation.
          let #(editable, _) = article.with_draft(article)
          PageArticleEdit(editable, auth)
        }
        Error(_) ->
          case articles.state {
            sync.InSync -> PageError(ArticleEditNotFound(id))
            sync.KVError(error) -> PageError(Other(error))
            _ -> Loading(route)
          }
      }
    }
    routes.About -> PageAbout
    routes.DjotDemo ->
      signed_in(session, route, "open the Djot demo", PageDjotDemo)
    routes.UrlShortIndex -> PageUrlShortIndex(kv_url)
    routes.UrlShortInfo(short) -> {
      use auth <- signed_in(session, route, "view short URL details")
      case dict.get(kv_url.data, short), kv_url.state {
        Ok(short_url), _ -> PageUrlShortInfo(short_url, auth)
        Error(_), sync.InSync -> PageError(Other("Short URL not found."))
        Error(_), sync.KVError(error) -> PageError(Other(error))
        Error(_), _ -> Loading(route)
      }
    }
    routes.UiComponents(tab) -> PageUiComponents(tab)
    routes.Chat -> PageChatIndex
    routes.ChatRoom(room_id, _) -> PageChatRoom(room_id)
    routes.Notifications(tab) -> PageNotifications(tab)
    routes.Access(tab) -> {
      use _ <- signed_in(session, route, "manage users and roles")
      PageAccess(routes.access_key(tab))
    }
    routes.Join -> PageJoin
    routes.Profile ->
      signed_in(session, route, "view your profile", PageProfile)
    routes.Debug(query) -> PageDebug(query)
    routes.Dashboard(query) -> {
      use _ <- signed_in(session, route, "view Phos traces")
      PageDashboard(query)
    }
    routes.NotFound(uri) -> PageNotFound(uri)
  }
}

// Keep the route while checking the session. A guest can sign in before any
// page-specific data is ready. The server still authorizes each operation.
fn signed_in(
  session: Session,
  route: Route,
  action: String,
  render: fn(session.SessionAuthenticated) -> Page,
) -> Page {
  case session {
    session.Pending -> Loading(route)
    session.Unauthenticated -> PageError(AuthenticationRequired(route, action))
    session.Authenticated(auth) -> render(auth)
  }
}

pub fn get_available_slugs(articles: List(Article)) -> List(String) {
  list.map(articles, fn(article) {
    case article {
      article.ArticleV1(_, slug, _, _, _, _, _, _, _, _, _, _) -> slug
    }
  })
}

// Helper function to find article by slug
fn find_article_by_slug(
  articles: List(Article),
  slug: String,
) -> Result(Article, Nil) {
  list.find(articles, fn(article) {
    case article {
      article.ArticleV1(_, article_slug, _, _, _, _, _, _, _, _, _, _) ->
        article_slug == slug
    }
  })
}

// Helper function to find article by id
fn find_article_by_id(
  articles: List(Article),
  id_string: String,
) -> Result(Article, Nil) {
  list.find(articles, fn(article) {
    case article {
      article.ArticleV1(article_id, _, _, _, _, _, _, _, _, _, _, _) ->
        article_id == id_string
    }
  })
}
