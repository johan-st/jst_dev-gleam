import games/lobby
import gleam/option.{None, Some}
import gleeunit/should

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
