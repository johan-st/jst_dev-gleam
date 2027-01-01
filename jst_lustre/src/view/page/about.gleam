import gleam/option.{None}
import lustre/element.{type Element}
import lustre/element/html
import routes
import view/ui

/// Describe the purpose of the personal site.
pub fn view() -> List(Element(msg)) {
  [
    ui.page_header("Hi, I’m Johan.", None),
    ui.content_container([
      ui.simple_paragraph(
        "I can start out wondering how to get a new blog post to show up without refreshing the page and end up reading about distributed systems. Getting to follow a question all the way down the rabbit hole is one of the most rewarding parts of building this site.",
      ),
      ui.simple_paragraph(
        "I’d like one place to keep my notes, build my own tools and automate the things I keep doing by hand. I’m building it here, mostly in Go and Gleam.",
      ),
      html.p([], [
        html.text("If you find something useful or just want to get in touch, "),
        ui.link_primary(
          "ping me here",
          routes.Notifications(routes.ContactChat),
        ),
        html.text("."),
      ]),
    ]),
  ]
}
