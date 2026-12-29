import gleam/string
import gleeunit/should
import lustre/element
import utils/jot_to_lustre

fn render(source: String) -> String {
  source
  |> jot_to_lustre.to_lustre
  |> element.fragment
  |> element.to_string
}

pub fn formatted_text_keeps_its_neighbours_test() {
  render("First *revision*. Another _inline_ example.")
  |> string.contains(
    "First <strong class=\"font-bold\">revision</strong>. Another <em class=\"italic\">inline</em> example.",
  )
  |> should.be_true
}

pub fn links_keep_nested_formatting_and_surrounding_text_test() {
  let html = render("See [the *guide*](/about) for `more`.")
  html |> string.contains("See <a ") |> should.be_true
  html |> string.contains(">the <strong ") |> should.be_true
  html |> string.contains(">guide</strong></a> for <code ") |> should.be_true
  html |> string.contains(">more</code>.") |> should.be_true
}
