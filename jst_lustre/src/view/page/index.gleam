import gleam/option.{Some}
import lustre/attribute as attr
import lustre/element.{type Element}
import lustre/element/html
import view/ui

/// Introduce the project and offer a first article or game.
pub fn view() -> List(Element(msg)) {
  [
    ui.page_header(
      "This was going to be a blog.",
      Some("It still is. You can also play Viking chess."),
    ),
    ui.content_container([
      ui.simple_paragraph(
        "I’m Johan. I build tools for myself here and write about what I learn. Sometimes I overengineer things for the fun of it.",
      ),
      html.div([attr.class("flex flex-wrap gap-3")], [
        ui.button_link(
          "Read NATS all the way down",
          "/article/nats-all-the-way-down",
          ui.ColorPink,
          False,
        ),
        ui.button_link(
          "Play Hnefatafl",
          "/games/hnefatafl",
          ui.ColorTeal,
          False,
        ),
      ]),
    ]),
  ]
}
