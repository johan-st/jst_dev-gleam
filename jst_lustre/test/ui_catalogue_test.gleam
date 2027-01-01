import gleam/list
import gleam/option.{None}
import gleam/string
import gleeunit/should
import lustre/element
import routes
import view/ui

@external(javascript, "./ui_catalogue.ffi.mjs", "missing_examples")
fn missing_examples() -> String

@external(javascript, "./ui_catalogue.ffi.mjs", "unshared_controls")
fn unshared_controls() -> String

pub fn shared_controls_have_live_examples_test() {
  missing_examples() |> should.equal("")
}

pub fn pages_use_shared_controls_test() {
  unshared_controls() |> should.equal("")
}

// Compare the rendered classes without duplicating style definitions here.
fn classes(control: element.Element(msg), tag: String) -> String {
  let assert Ok(#(_, after_tag)) =
    element.to_string(control) |> string.split_once("<" <> tag <> " ")
  let assert Ok(#(attributes, _)) = string.split_once(after_tag, ">")
  let assert Ok(#(_, value)) = string.split_once(attributes, "class=\"")
  let assert Ok(#(styles, _)) = string.split_once(value, "\"")
  styles
}

pub fn submit_matches_action_button_in_each_state_test() {
  list.each(
    [ui.ButtonStateNormal, ui.ButtonStatePending, ui.ButtonStateDisabled],
    fn(state) {
      let action = ui.button_on_click("Save", ui.ColorTeal, state, Nil)
      ui.submit("Save", ui.ColorTeal, state)
      |> classes("button")
      |> should.equal(classes(action, "button"))
    },
  )
}

pub fn native_fields_match_existing_text_input_test() {
  let input = ui.form_input("Role", "", "", "text", False, None, fn(_) { Nil })
  let style = classes(input, "input")
  ui.form_field("Role", "role", "role", "text", False, "", None, [])
  |> classes("input")
  |> should.equal(style)
  ui.form_select("Role", "role", "role", [], "", fn(_) { Nil }, [])
  |> classes("select")
  |> should.equal(style)
}

pub fn dropdown_options_have_an_opaque_background_and_readable_text_test() {
  let dropdown =
    ui.form_select(
      "Role",
      "role",
      "role",
      [#("", "No role"), #("Member", "Member")],
      "Member",
      fn(_) { Nil },
      [],
    )
  let styles = classes(dropdown, "option") |> string.split(" ")
  list.contains(styles, "bg-zinc-800") |> should.be_true
  list.contains(styles, "text-zinc-100") |> should.be_true
}

pub fn tabbed_panel_keeps_the_views_mounted_and_one_tab_in_the_focus_order_test() {
  let tabs = [
    ui.Tab(
      routes.GameRoom("ABCD2345", routes.GameLog, routes.latest),
      "Game log",
      0,
      element.text("Starting position"),
    ),
    ui.Tab(
      routes.GameRoom("ABCD2345", routes.RoomChat(None), routes.latest),
      "Chat",
      3,
      element.text("A saved draft"),
    ),
  ]
  let view =
    ui.tabbed_panel(
      "room",
      "Views",
      element.none(),
      tabs,
      routes.GameRoom("ABCD2345", routes.GameLog, routes.latest),
    )
    |> element.to_string
  string.contains(view, "href=\"/games/hnefatafl/ABCD2345?tab=chat\"")
  |> should.be_true
  string.contains(view, "role=\"tablist\"") |> should.be_true
  string.contains(view, "aria-controls=\"room-panel-1\"") |> should.be_true
  string.contains(view, "aria-labelledby=\"room-tab-1\"") |> should.be_true
  string.contains(view, "3 unread") |> should.be_true
  string.contains(view, "A saved draft") |> should.be_true
  string.contains(view, "Starting position") |> should.be_true
  string.split(view, "aria-selected=\"true\"") |> list.length |> should.equal(2)
  string.split(view, "tabindex=\"-1\"") |> list.length |> should.equal(2)
}

pub fn compact_pickers_stay_one_line_in_the_game_log_test() {
  let options = [#("2", "Current · 2"), #("1", "Game 1")]
  let picker =
    ui.compact_select("Game in this room", options, "2", fn(_) { Nil })
  let styles = classes(picker, "select") |> string.split(" ")
  list.contains(styles, "h-9") |> should.be_true
  list.contains(styles, "truncate") |> should.be_true
}
