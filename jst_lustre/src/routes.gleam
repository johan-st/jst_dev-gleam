import gleam/int
import gleam/list
import gleam/option.{type Option, None, Some}
import gleam/result
import gleam/string
import gleam/uri.{type Uri}

/// Tabs are destinations. Each has a canonical URL and a round-trip test.
pub type ContactTab {
  ContactChat
  OneWay
}

pub type GameTab {
  GameLog
  Computer
  RoomChat(message: Option(String))
  Rules
}

/// An omitted round follows the current game. An omitted move follows the
/// last position in that round. Move zero is the starting position.
pub type Replay {
  Replay(round: Option(Int), move: Option(Int))
}

/// Default for new rooms and links from the lobby.
pub const latest = Replay(None, None)

pub type AccessTab {
  People
  Roles
  Invites
  Actions
}

pub type ExampleTab {
  Private
  Request
  ChatExample
  Links
}

/// Keep navigation independent of the current session and loaded data.
pub type Route {
  Index
  Articles
  Article(slug: String)
  ArticleEdit(id: String)
  About
  DjotDemo
  Games
  Grid
  Hnefatafl
  GameRoom(room: String, tab: GameTab, replay: Replay)

  // CHAT
  Chat
  ChatRoom(room: String, message: Option(String))

  // URL SHORTENER
  UrlShortIndex
  UrlShortInfo(String)

  // UI COMPONENTS
  UiComponents(tab: ExampleTab)

  // NOTIFICATIONS
  Notifications(tab: ContactTab)

  // PROFILE
  Profile
  Access(tab: AccessTab)
  Join

  // DEBUG
  Debug(query: Option(String))
  Dashboard(query: Option(String))

  /// It's good practice to store whatever `Uri` we failed to match in case we
  /// want to log it or hint to the user that maybe they made a typo.
  NotFound(uri: Uri)
}

fn field(query: List(#(String, String)), name: String) -> String {
  list.key_find(query, name) |> result.unwrap("")
}

fn replay_number(value: String, minimum: Int) -> Option(Int) {
  case int.parse(value) {
    Ok(n) if n >= minimum && n <= 9_007_199_254_740_991 -> Some(n)
    _ -> None
  }
}

/// Remove malformed replay fields before admission. Preserve the raw encoding
/// of unrelated fields and the one-use invitation fragment.
pub fn clean_replay(location: Uri) -> Uri {
  case location.query {
    None -> location
    Some(raw) ->
      case from_uri(location) {
        GameRoom(..) -> {
          let query =
            raw
            |> string.split("&")
            |> list.filter(valid_replay_field)
            |> string.join("&")
          case query {
            "" -> uri.Uri(..location, query: None)
            _ -> uri.Uri(..location, query: Some(query))
          }
        }
        _ -> location
      }
  }
}

fn valid_replay_field(pair: String) -> Bool {
  let #(key, value) = string.split_once(pair, "=") |> result.unwrap(#(pair, ""))
  case segment(key) {
    "round" ->
      replay_number(segment(string.replace(value, "+", " ")), 1) != None
    "move" -> replay_number(segment(string.replace(value, "+", " ")), 0) != None
    _ -> True
  }
}

// JetStream sequences are decimal strings, potentially larger than a JS integer.
fn message(query: List(#(String, String))) -> Option(String) {
  let seq = field(query, "message")
  case seq {
    "" | "0" <> _ -> None
    _ ->
      case
        string.length(seq) <= 20
        && list.all(string.to_graphemes(seq), fn(c) {
          string.contains("0123456789", c)
        })
      {
        True -> Some(seq)
        False -> None
      }
  }
}

/// Parse both incoming browser locations and internal links. Invitation
/// fragments are redeemed separately and never become part of a route.
pub fn from_uri(uri: Uri) -> Route {
  let query = case uri.query {
    Some(raw) -> uri.parse_query(raw) |> result.unwrap([])
    None -> []
  }
  let tab = field(query, "tab")
  case uri.path_segments(uri.path) {
    [] -> Index
    ["articles"] -> Articles
    ["article", slug] -> Article(segment(slug))
    ["article", id, "edit"] -> ArticleEdit(segment(id))
    ["about"] -> About
    ["djot-demo"] -> DjotDemo
    ["games"] -> Games
    ["games", "grid"] -> Grid
    ["games", "hnefatafl"] -> Hnefatafl
    ["games", "hnefatafl", room] -> {
      let panel = case tab {
        "chat" -> RoomChat(message(query))
        "rules" -> Rules
        "computer" -> Computer
        _ -> GameLog
      }
      let replay =
        Replay(
          round: replay_number(field(query, "round"), 1),
          move: replay_number(field(query, "move"), 0),
        )
      GameRoom(segment(room), panel, replay)
    }
    ["chat"] -> Chat
    ["chat", id] -> ChatRoom(segment(id), message(query))
    ["url"] -> UrlShortIndex
    ["url", uid] -> UrlShortInfo(segment(uid))
    ["ui-components"] ->
      UiComponents(case tab {
        "request" -> Request
        "chat" -> ChatExample
        "links" -> Links
        _ -> Private
      })
    ["push-me"] | ["notifications"] ->
      Notifications(case tab {
        "push" -> OneWay
        _ -> ContactChat
      })
    ["profile"] -> Profile
    ["admin", "users"] ->
      Access(case tab {
        "roles" -> Roles
        "invites" -> Invites
        "actions" -> Actions
        _ -> People
      })
    ["join"] | ["join", "accept"] -> Join
    ["debug"] -> Debug(uri.query)
    ["dashboard"] -> Dashboard(uri.query)
    _ -> NotFound(uri)
  }
}

fn segment(encoded: String) -> String {
  uri.percent_decode(encoded) |> result.unwrap(encoded)
}

/// The directory API uses the same keys as the browser.
pub fn access_key(tab: AccessTab) -> String {
  case tab {
    People -> "people"
    Roles -> "roles"
    Invites -> "invites"
    Actions -> "actions"
  }
}

fn message_fields(seq: Option(String)) -> List(#(String, String)) {
  case seq {
    None -> []
    Some(id) -> [#("message", id)]
  }
}

fn game_fields(tab: GameTab, replay: Replay) -> List(#(String, String)) {
  let panel = case tab {
    GameLog -> []
    RoomChat(seq) -> [#("tab", "chat"), ..message_fields(seq)]
    Rules -> [#("tab", "rules")]
    Computer -> [#("tab", "computer")]
  }
  let position = case replay.move {
    None -> []
    Some(move) -> [#("move", int.to_string(move))]
  }
  list.append(panel, case replay.round {
    None -> position
    Some(round) -> [#("round", int.to_string(round)), ..position]
  })
}

fn query_string(fields: List(#(String, String))) -> String {
  case fields {
    [] -> ""
    _ -> "?" <> uri.query_to_string(fields)
  }
}

/// The only formatter for page links and programmatic navigation.
pub fn to_string(route: Route) -> String {
  case route {
    Index -> "/"
    About -> "/about"
    Articles -> "/articles"
    Article(slug) -> "/article/" <> uri.percent_encode(slug)
    ArticleEdit(id) -> "/article/" <> uri.percent_encode(id) <> "/edit"
    DjotDemo -> "/djot-demo"
    Games -> "/games"
    Grid -> "/games/grid"
    Hnefatafl -> "/games/hnefatafl"
    GameRoom(room, tab, replay) ->
      "/games/hnefatafl/"
      <> uri.percent_encode(room)
      <> query_string(game_fields(tab, replay))
    Chat -> "/chat"
    ChatRoom(id, seq) ->
      "/chat/" <> uri.percent_encode(id) <> query_string(message_fields(seq))
    UrlShortIndex -> "/url"
    UrlShortInfo(id) -> "/url/" <> uri.percent_encode(id)
    UiComponents(Private) -> "/ui-components"
    UiComponents(Request) -> "/ui-components?tab=request"
    UiComponents(ChatExample) -> "/ui-components?tab=chat"
    UiComponents(Links) -> "/ui-components?tab=links"
    Notifications(ContactChat) -> "/push-me"
    Notifications(OneWay) -> "/push-me?tab=push"
    Profile -> "/profile"
    Access(tab) -> "/admin/users?tab=" <> access_key(tab)
    Join -> "/join"
    Debug(None) -> "/debug"
    Debug(Some(query)) -> "/debug?" <> query
    Dashboard(None) -> "/dashboard"
    Dashboard(Some(query)) -> "/dashboard?" <> query
    NotFound(uri) -> uri.to_string(uri)
  }
}

/// Only intentional message jumps create a link. Ordinary scrolling stays local.
pub fn message_target(route: Route) -> Option(String) {
  case route {
    ChatRoom(_, seq) | GameRoom(_, RoomChat(seq), _) -> seq
    _ -> None
  }
}

/// Set or clear the target without leaving the current conversation.
pub fn with_message(route: Route, message: Option(String)) -> Route {
  case route {
    ChatRoom(id, _) -> ChatRoom(id, message)
    GameRoom(id, RoomChat(_), replay) -> GameRoom(id, RoomChat(message), replay)
    _ -> route
  }
}

/// Build a relative URI, keeping query parameters out of the path.
pub fn to_uri(route: Route) -> Uri {
  let assert Ok(uri) = route |> to_string |> uri.parse
  uri
}

/// Highlight parent links independently of selected tabs or linked messages.
pub fn is_sub(route route: Route, maybe_sub sub: Route) -> Bool {
  do_is_sub(
    uri.path_segments(to_uri(route).path),
    uri.path_segments(to_uri(sub).path),
  )
}

fn do_is_sub(main, sub) {
  case main, sub {
    [], _ -> True
    _, [] -> False
    [a, ..aa], [b, ..bb] -> {
      case a == b {
        True -> do_is_sub(aa, bb)
        False -> False
      }
    }
  }
}
