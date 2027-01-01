# Phos dashboard handover · Span kind and service identity

**The jst.dev adapter supplies separate `service.namespace` and `service.name` attributes.** [Phos v0.3.0](https://github.com/johan-st/phos/releases/tag/v0.3.0) displays the kind and qualified service in the waterfall, Ancestry, selected header and Overview.

## Reproduce offline

To run the regression test against Phos v0.3.0, use a temporary copy of its
`internal/dashboard/ui` directory. Copy [join_test.gleam](testdata/join_test.gleam)
and [join_ffi.mjs](testdata/join_ffi.mjs) into `test/` and
[join-spans.json](testdata/join-spans.json) into `test/fixtures/`. Run
`gleam test` from the copied UI directory. The test checks span identity,
ancestry, parentage and filtering using synthetic data.

Use the [synthetic span feed](testdata/join-spans.json) with the test helpers in `internal/dashboard/ui/test/span_feed_test.gleam`. Import `dashboard/spans as raw`, decode the fixture with `raw.parse`, and call `raw.apply(raw.empty(), frame)`. Pass the resulting data to `project.page` with this route.

```text
/dashboard?trace_id=aabbccdd00112233aabbccdd00112233&span_id=3333333333333333
```

The expected rows show who waited and who did the work.

```text
SERVER    jst.web          POST /api/games/hnefatafl/{id}/join  193 ms
└ CLIENT  jst.web          svc.game.hnefatafl.join             109 ms
  └ SERVER  jst.hnefatafl  svc.game.hnefatafl.join              36 ms
```

The client duration includes the handler. Keep both names, durations and parent links intact. The fixture contains no production identifiers or credentials.

## Data and rendering

- The dashboard receives a numeric `Span.kind` in `spans.gleam`. Phos uses `0 INTERNAL`, `1 SERVER`, `2 CLIENT`, `3 PRODUCER`, `4 CONSUMER` in `option.go`. [OpenTelemetry describes the roles](https://opentelemetry.io/docs/specs/otel/trace/api/#spankind).
- The namespace is `jst`. The client emits `service.name=web` and the handler emits `service.name=hnefatafl`. Join the two fields only for display. Keep the original NATS subject, span IDs, parent IDs and `service.version`.
- The jst.dev adapter handles the application header and translates older `jst.component` values before passing spans to Phos. Phos needs no application-specific field handling. Older responders can legitimately have kind `CONSUMER`.

## Acceptance checks

1. Select both same-name rows by ID. The client shows `CLIENT jst.web`, the handler shows `SERVER jst.hnefatafl`, and the selected ancestry agrees. Repeat after a live update and a cached reload.
2. Filter on namespace `jst` and service `hnefatafl`. Confirm that the handler matches and the trace still identifies `web` as the root service. Check older traces without a namespace and preserve failure markers, durations and collapse behavior.
3. At 390 px and desktop widths, verify that labels wrap, the selected operation stays readable and tabs do not cover the details. Use text so the distinction survives without color.
