import gleam/dynamic.{type Dynamic}
import gleam/dynamic/decode as dec
import gleam/result
import gleam/uri.{type Uri}
import lustre/attribute.{type Attribute}
import lustre/event

@external(javascript, "../app.ffi.mjs", "pressed_link")
fn pressed_link(event: Dynamic) -> String

/// Delegate site links once so nested header elements cannot both navigate.
pub fn navigation(name: String, navigate: fn(Uri) -> msg) -> Attribute(msg) {
  use ev <- event.on(name)
  case pressed_link(ev) {
    "" -> Error([])
    path ->
      uri.parse(path) |> result.map(navigate) |> result.map_error(fn(_) { [] })
  }
}

/// Activate on the primary press only. Leave other mouse buttons alone.
pub fn primary_down(msg: msg) -> Attribute(msg) {
  use ev <- event.on("mousedown")
  case dec.run(ev, dec.at(["button"], dec.int)) {
    Ok(0) -> Ok(msg)
    _ -> Error([])
  }
}

/// Keep button-down feedback while supporting keyboard button activation.
pub fn keyboard_click(msg: msg) -> Attribute(msg) {
  use ev <- event.on("click")
  case dec.run(ev, dec.at(["detail"], dec.int)) {
    Ok(0) -> Ok(msg)
    _ -> Error([])
  }
}

/// Mouse helpers
/// on mousedown, dispatch msg except when right-click (button == 2)
pub fn on_mouse_down_no_right(msg: msg) -> Attribute(msg) {
  use ev <- event.on("mousedown")
  let decoder = {
    use button <- dec.field("button", dec.int)
    case button {
      2 -> dec.failure(msg, "LeftOrMiddleClick")
      _ -> dec.success(msg)
    }
  }
  dec.run(ev, decoder)
  |> result.map_error(fn(_errs) { [] })
}
