//// Coordinates and pieces are presentation only. The server supplies legal moves.

import games/hnefatafl as game
import gleam/int
import gleam/list
import gleam/option.{None, Some}
import gleam/string
import lustre/attribute as attr
import lustre/element.{type Element}
import lustre/element/html
import lustre/element/svg
import lustre/event

const opening = "...AAA.......A........D....A...D...AAADDKDDAAA...D...A....D........A.......AAA..."

const files = "ABCDEFGHI"

const camps = [
  "D1", "E1", "F1", "E2", "I4", "I5", "I6", "H5", "D9", "E9", "F9", "E8", "A4",
  "A5", "A6", "B5",
]

/// Shield, round shield with the site's slashes, and crown. Their silhouettes
/// distinguish the two armies and the king at small sizes and without color.
pub fn piece(code: String) -> Element(msg) {
  let #(color, path) = case code {
    "D" -> #(
      "text-teal-300",
      "M16 1 29 6v9q0 10-13 16Q3 25 3 15V6Z M9 12l7-5 7 5v4l-7-5-7 5Z",
    )
    "A" -> #(
      "text-pink-400",
      "M16 1a15 15 0 1 1 0 30 15 15 0 1 1 0-30Z M8 24l6-16h3l-6 16Z M15 24l6-16h3l-6 16Z",
    )
    "K" -> #(
      "text-orange-300",
      "M1 7l9 7 6-12 6 12 9-7-4 17H5Z M5 26h22v3H5Z M13 17l3 4 3-4-3-4Z",
    )
    _ -> #("", "")
  }
  case path {
    "" -> element.none()
    _ ->
      html.svg(
        [
          attr.class("hf-piece " <> color),
          attr.attribute("viewBox", "0 0 32 32"),
          attr.attribute("aria-hidden", "true"),
          attr.attribute("fill", "currentColor"),
          attr.attribute("fill-rule", "evenodd"),
        ],
        [svg.path([attr.attribute("d", path)])],
      )
  }
}

fn name(code: String) -> String {
  case code {
    "D" -> "defender"
    "A" -> "attacker"
    "K" -> "king"
    _ -> "empty"
  }
}

fn coordinates(square: String) -> Result(#(Int, Int), Nil) {
  let col = string.slice(square, 0, 1)
  let row = string.slice(square, 1, 1)
  case string.split_once(files, col), int.parse(row) {
    Ok(#(before, _)), Ok(rank) if rank >= 1 && rank <= 9 ->
      Ok(#(string.length(before), rank - 1))
    _, _ -> Error(Nil)
  }
}

/// Read the destination in a replay frame so king moves show a crown.
pub fn piece_at(board: String, square: String) -> String {
  case coordinates(square) {
    Ok(#(x, y)) -> string.slice(board, y * 9 + x, 1)
    Error(_) -> ""
  }
}

// The destination owns the piece throughout the slide. Offsets are measured
// in cells so the animation stays aligned when the board is resized.
fn slide(code: String, from: String, to: String) -> Element(msg) {
  case coordinates(from), coordinates(to) {
    Ok(#(x1, y1)), Ok(#(x2, y2)) ->
      html.span(
        [
          attr.class("hf-slide"),
          attr.style([
            #("--hf-dx", int.to_string(x1 - x2)),
            #("--hf-dy", int.to_string(y1 - y2)),
          ]),
        ],
        [piece(code)],
      )
    _, _ -> piece(code)
  }
}

fn token(
  code: String,
  square: String,
  frame: game.Frame,
  motion: game.Motion,
) -> Element(msg) {
  case motion {
    game.Still -> piece(code)
    game.Forward(_) if square == frame.to -> slide(code, frame.from, frame.to)
    game.Forward(previous) ->
      case list.contains(frame.captures, square) {
        True ->
          html.span([attr.class("hf-capture")], [
            piece(piece_at(previous, square)),
          ])
        False -> piece(code)
      }
    game.Backward(move) if square == move.from ->
      slide(code, move.to, move.from)
    game.Backward(move) ->
      case list.contains(move.captures, square) {
        True -> html.span([attr.class("hf-restore")], [piece(code)])
        False -> piece(code)
      }
  }
}

fn mark(label: String, class: String) -> Element(msg) {
  html.span(
    [attr.class("hf-axis " <> class), attr.attribute("aria-hidden", "true")],
    [html.text(label)],
  )
}

fn cell(
  code: String,
  index: Int,
  selected: String,
  legal: List(game.Move),
  frame: game.Frame,
  motion: game.Motion,
  preview: Bool,
) -> Element(game.Msg) {
  let x = index % 9
  let y = index / 9
  let col = string.slice(files, x, 1)
  let row = int.to_string(y + 1)
  let square = col <> row
  let target = list.contains(legal, game.Move(selected, square))
  let movable = list.any(legal, fn(m) { m.from == square })
  let classes =
    attr.classes([
      #("hf-cell", True),
      #("hf-dark", index % 2 == 1),
      #("hf-camp", list.contains(camps, square)),
      #("hf-throne", square == "E5"),
      #("hf-empty", code == "."),
      #("hf-finish", code == "K" && frame.end != ""),
      #("hf-last", square == frame.from || square == frame.to),
      #("hf-taken", list.contains(frame.captures, square)),
      #("hf-escape", list.contains(frame.targets, square)),
      #("hf-possible", target),
      #("hf-selected", selected == square),
    ])
  let contents = [
    case y {
      0 -> mark(col, "hf-top")
      _ -> element.none()
    },
    case x {
      0 -> mark(row, "hf-left")
      _ -> element.none()
    },
    token(code, square, frame, motion),
  ]
  case preview {
    True -> html.div([classes], contents)
    False ->
      html.button(
        [
          classes,
          attr.type_("button"),
          attr.disabled(!movable && !target),
          attr.attribute(
            "aria-label",
            square
              <> " "
              <> case target {
              True -> "move here"
              False -> name(code)
            },
          ),
          attr.attribute("aria-pressed", case selected == square {
            True -> "true"
            False -> "false"
          }),
          event.on_click(game.Square(square)),
        ],
        contents,
      )
  }
}

// Only lift the moving piece. Captures, escape routes and the outcome wait
// for the authoritative frame, and the timeline never sees this projection.
fn project(frame: game.Frame, move: game.Move) -> game.Frame {
  case coordinates(move.from), coordinates(move.to) {
    Ok(#(x, y)), Ok(#(u, v)) -> {
      let code = piece_at(frame.board, move.from)
      let board =
        string.to_graphemes(frame.board)
        |> list.index_map(fn(piece, i) {
          case i {
            _ if i == y * 9 + x -> "."
            _ if i == v * 9 + u -> code
            _ -> piece
          }
        })
        |> string.concat
      game.Frame(
        ..frame,
        board:,
        from: move.from,
        to: move.to,
        captures: [],
        targets: [],
      )
    }
    _, _ -> frame
  }
}

/// Draw the board with an optional, reversible preview at the live position.
pub fn view(model: game.Model, frame: game.Frame) -> Element(game.Msg) {
  let legal = case model.room {
    Some(room) ->
      case game.can_play(model, room) {
        True -> room.legal
        False -> []
      }
    None -> []
  }
  let #(frame, sending) = case model.cursor, model.delivery {
    None, game.Sending(move) -> #(project(frame, move), True)
    _, _ -> #(frame, False)
  }
  html.div([attr.class("hf-rim")], [
    html.div(
      [
        attr.classes([#("hf-grid", True), #("hf-sending", sending)]),
        attr.role("group"),
        attr.attribute("aria-label", "Hnefatafl board"),
      ],
      string.to_graphemes(frame.board)
        |> list.index_map(fn(code, i) {
          cell(
            code,
            i,
            model.selected,
            legal,
            frame,
            model.motion,
            model.room == None,
          )
        }),
    ),
  ])
}

/// The lobby illustration is replaced by the server's first frame on creation.
pub fn preview() -> Element(game.Msg) {
  view(
    game.init("", None),
    game.Frame(opening, "defenders", "", "", [], [], "", "", ""),
  )
}
