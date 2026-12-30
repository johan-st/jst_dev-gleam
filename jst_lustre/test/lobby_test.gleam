import games/hnefatafl as game
import games/lobby
import gleam/json
import gleam/option.{None, Some}
import gleam/string
import gleeunit/should
import lustre/element
import session
import view/page/hnefatafl as page

const first = "{\"id\":\"ABCD2345\",\"role\":\"attackers\",\"status\":\"invitation\",\"other\":\"Mira\",\"round\":1,\"invite_version\":2}"

const second = "{\"id\":\"ABCD2346\",\"role\":\"defenders\",\"status\":\"turn\",\"other\":\"Guest\",\"round\":1,\"invite_version\":0}"

const accepted = "{\"id\":\"ABCD2345\",\"role\":\"attackers\",\"status\":\"playing\",\"other\":\"Mira\",\"round\":1,\"invite_version\":0}"

const removed = "{\"id\":\"ABCD2345\",\"role\":\"\",\"status\":\"removed\",\"other\":\"\",\"round\":0,\"invite_version\":0}"

fn receive(model: lobby.Model, data: String) -> lobby.Model {
  let #(model, _) = lobby.update(model, lobby.Received(data))
  model
}

pub fn invitations_and_games_are_replaced_by_room_test() {
  let model = receive(lobby.init(), "[" <> first <> "," <> second <> "]")
  let assert Some([invite, game]) = model.rows
  invite.version |> should.equal(2)
  let #(waiting, _) = lobby.update(model, lobby.Reply(invite, True))
  let changed = receive(waiting, accepted)
  changed.pending |> should.equal(invite.id)
  let assert Some([joined, other]) = changed.rows
  joined.status |> should.equal("playing")
  other |> should.equal(game)
  receive(changed, removed).rows |> should.equal(Some([game]))
  receive(changed, "[]").rows |> should.equal(Some([]))
}

pub fn keep_games_warm_only_in_the_same_session_test() {
  let #(model, _) = lobby.sync(lobby.init(), True, False, False)
  let loaded = receive(model, "[" <> first <> "]")
  let #(away, _) = lobby.sync(loaded, False, False, False)
  let #(back, _) = lobby.sync(away, True, False, False)
  back |> should.equal(loaded)
  let #(renewed, _) = lobby.sync(back, True, False, True)
  renewed.rows |> should.equal(loaded.rows)
  let #(lost, _) = lobby.update(back, lobby.Disconnected)
  lost.rows |> should.equal(None)
  let #(logout, _) = lobby.sync(loaded, False, True, True)
  logout |> should.equal(lobby.init())
}

pub fn only_authorized_accounts_see_the_directory_test() {
  let guest = game.init("", None)
  let loaded =
    receive(
      lobby.init(),
      "[" <> first <> "," <> second <> "," <> accepted <> "]",
    )
  let cached = lobby.Model(..loaded, error: "Private error")
  let render = fn(auth) {
    page.games(game.Model(..guest, auth:), cached, lobby.Disconnected, fn(msg) {
      msg
    })
    |> element.to_string
  }
  let assert Ok(denied) =
    json.parse(
      "{\"subject\":\"player\",\"expiresAt\":1900000000,\"permissions\":[]}",
      session.session_decoder(),
    )
  let assert Ok(member) =
    json.parse(
      "{\"subject\":\"player\",\"expiresAt\":1900000000,\"permissions\":[\"hnefatafl.live\",\"hnefatafl.create\"]}",
      session.session_decoder(),
    )
  lobby.can_list(session.Pending) |> should.be_false
  lobby.can_list(session.Unauthenticated) |> should.be_false
  lobby.can_list(denied) |> should.be_false
  let signed_out = render(session.Unauthenticated)
  string.contains(signed_out, "Sign In") |> should.be_true
  string.contains(signed_out, "ABCD234") |> should.be_false
  string.contains(signed_out, "Mira") |> should.be_false
  string.contains(signed_out, "Private error") |> should.be_false
  string.contains(render(denied), "ABCD234") |> should.be_false
  lobby.can_list(member) |> should.be_true
  let signed_in = render(member)
  string.contains(signed_in, "Your games") |> should.be_true
  string.contains(signed_in, "Mira") |> should.be_true
  string.contains(signed_in, "New game") |> should.be_false
}
