//// Shared computer setup and in-game opponent controls.

import games/computer as bot
import games/hnefatafl as game
import gleam/int
import gleam/option.{None, Some}
import lustre/attribute as a
import lustre/element.{type Element}
import lustre/element/html as h
import view/ui

fn select(
  label: String,
  options: List(#(String, String)),
  value: String,
  field: bot.Field,
  disabled: Bool,
) -> Element(game.Msg) {
  ui.labeled_compact_select(
    label,
    options,
    value,
    fn(v) { game.Edit(field, v) },
    disabled,
  )
}

fn presets(model: game.Model) -> Element(game.Msg) {
  let current = bot.difficulty(model.draft)
  let options = [#("Easy", "Easy"), #("Normal", "Normal"), #("Hard", "Hard")]
  let options = case current {
    "Custom" -> [#("Custom", "Custom"), ..options]
    _ -> options
  }
  select(
    "Difficulty",
    options,
    current,
    bot.Difficulty,
    model.pending || model.changing != None,
  )
}

fn hint(text: String) -> Element(msg) {
  h.p([a.class("text-xs leading-relaxed text-zinc-400")], [h.text(text)])
}

fn validation(model: game.Model) -> Element(msg) {
  case bot.encode(model.draft) {
    Error(reason) ->
      h.p([a.role("alert"), a.class("text-xs text-orange-300")], [
        h.text(reason),
      ])
    Ok(_) -> element.none()
  }
}

fn fields(model: game.Model) -> Element(game.Msg) {
  let s = model.draft
  let locked = model.pending || model.changing != None
  let number = fn(label, field, value, min, max, step) {
    ui.compact_number(
      label,
      value,
      min,
      max,
      step,
      fn(v) { game.Edit(field, v) },
      locked,
    )
  }
  h.div([a.class("grid gap-2 min-w-0")], [
    h.div([a.class("grid grid-cols-2 gap-2")], [
      number("Time (ms)", bot.Time, s.time, "0", "5000", "1"),
      number("Steps", bot.Steps, s.steps, "0", "10000000", "1"),
    ]),
    hint(
      "One step tests one move. The first limit wins. Set either to 0 to disable it. Hard cap 5 s.",
    ),
    h.div([a.class("grid grid-cols-2 gap-2")], [
      number("Max depth", bot.Depth, s.depth, "1", "16", "1"),
      number("Top moves", bot.Top, s.top, "1", "100", "1"),
      select(
        "Odds",
        [#("equal", "Equal"), #("log", "Logarithmic")],
        s.odds,
        bot.Odds,
        locked || s.top == "1",
      ),
      number("Seed", bot.Seed, s.seed, "0", "2147483647", "1"),
    ]),
    case s.odds, s.top {
      "log", top if top != "1" ->
        number(
          "Coefficient",
          bot.Coefficient,
          s.coefficient,
          "0.1",
          "10",
          "any",
        )
      _, _ -> element.none()
    },
    hint(bot.odds_hint(s)),
    hint(
      "Depth counts turns ahead. For a repeatable search, use steps and the same seed. A timer can change the result.",
    ),
  ])
}

/// Let the player configure the opening move before the room exists.
pub fn setup(model: game.Model) -> Element(game.Msg) {
  h.div([a.class("grid gap-2")], [
    presets(model),
    ui.disclosure(
      "Computer settings",
      ui.Plain("hf-rules text-sm"),
      model.tuning_open,
      game.ToggleTuning,
      [h.div([a.class("mt-2")], [fields(model)])],
    ),
    validation(model),
  ])
}

fn conflict() -> Element(game.Msg) {
  h.div([a.class("grid gap-1")], [
    h.p([a.role("alert"), a.class("text-xs text-orange-300")], [
      h.text("Settings changed in another tab. Your draft is still here."),
    ]),
    h.div([a.class("grid grid-cols-2 gap-2")], [
      ui.compact_action(
        "Keep draft",
        "Keep draft",
        ui.ColorTeal,
        ui.ButtonStateNormal,
        game.KeepDraft,
      ),
      ui.compact_action(
        "Use saved",
        "Use saved settings",
        ui.ColorNeutral,
        ui.ButtonStateNormal,
        game.ResetDraft,
      ),
    ]),
  ])
}

/// Apply explicitly so that editing intermediate values never starts a search.
pub fn panel(model: game.Model, room: game.Room) -> Element(game.Msg) {
  let changed = bot.changed(model.draft, room.settings)
  let state = case model.changing, bot.encode(model.draft) {
    Some(game.Save), _ -> ui.ButtonStatePending
    Some(_), _ | _, Error(_) -> ui.ButtonStateDisabled
    _, _ if !changed || !model.online || model.pending -> ui.ButtonStateDisabled
    _, _ -> ui.ButtonStateNormal
  }
  ui.action_form(game.SubmitComputer(game.Save), [
    h.div([a.class("grid gap-2 min-w-0 pb-1")], [
      presets(model),
      fields(model),
      case game.search_at(model, room) {
        Ok(report)
          if report.steps > 0
          && report.steps <= 10_000_000
          && model.changing == None
          && !model.pending
        -> {
          let label =
            "Use move "
            <> int.to_string(report.ply)
            <> "’s settings and step count"
          h.div([a.class("grid justify-items-start")], [
            ui.quiet_action(label, label, game.LoadSearch),
            hint(
              "To repeat the search, branch from the position just before that move.",
            ),
          ])
        }
        _ -> element.none()
      },
      hint(
        "Applies to the next computer turn, including branches and rematches.",
      ),
      h.div(
        [
          a.class(case changed {
            True -> "sticky bottom-0 grid gap-1 bg-zinc-900 pt-1.5"
            False -> "grid gap-1 pt-1.5"
          }),
        ],
        [
          validation(model),
          case model.settings_conflict && model.changing == None {
            True -> conflict()
            False ->
              h.div(
                [
                  a.class(
                    "grid grid-cols-[minmax(0,1fr)_auto] items-center gap-2",
                  ),
                ],
                [
                  ui.submit(
                    case changed {
                      True -> "Apply settings"
                      False -> "Settings saved"
                    },
                    ui.ColorTeal,
                    state,
                  ),
                  case changed && model.changing == None {
                    True ->
                      ui.quiet_action(
                        "Discard",
                        "Discard changes",
                        game.ResetDraft,
                      )
                    False -> element.none()
                  },
                ],
              )
          },
        ],
      ),
    ]),
  ])
}
