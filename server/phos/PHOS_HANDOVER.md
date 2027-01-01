# Phos dashboard handover · Show span kind and component

**Show the span kind and the emitting component beside each operation in the waterfall, Ancestry and selected span header.** Include both fields in Overview. On Phos v0.1.0, one NATS request looks like two calls because both spans have the same subject and the UI displays only their names.

## Reproduce offline

Use the [synthetic span feed](testdata/join-spans.json) with the test helpers in `internal/dashboard/ui/test/span_feed_test.gleam`. Import `dashboard/spans as raw`, decode the fixture with `raw.parse`, and call `raw.apply(raw.empty(), frame)`. Pass the resulting data to `project.page` with this route.

```text
/dashboard?trace_id=aabbccdd00112233aabbccdd00112233&span_id=3333333333333333
```

The current ancestry ends with two identical labels. The expected rows show who waited and who did the work.

```text
SERVER  web          POST /api/games/hnefatafl/{id}/join  193 ms
└ CLIENT  web          svc.game.hnefatafl.join             109 ms
  └ SERVER  hnefatafl    svc.game.hnefatafl.join            36 ms
```

The client duration includes the handler. Keep both names, durations and parent links intact. The fixture contains no production identifiers or credentials.

## Data and rendering

- The dashboard already receives a numeric `Span.kind` in `spans.gleam`. Phos v0.1.0 uses `0 INTERNAL`, `1 SERVER`, `2 CLIENT`, `3 PRODUCER`, `4 CONSUMER` in `option.go`. Use the Phos mapping for this feed. [OpenTelemetry describes the roles](https://opentelemetry.io/docs/specs/otel/trace/api/#spankind).
- Read the optional string attribute `jst.component` from each span. Keep `service.name` as the application identity. A caller and a responder can share the same service name. Omit an absent component and show unknown kinds neutrally. Older jst.dev responders may legitimately appear as `CONSUMER`.
- In `internal/dashboard/ui/src/dashboard/`, carry the two values through `project.gleam` into `Row`, `Ancestor` and `ItemDetail` in `protocol.gleam`. Preserve the existing `kind` field that distinguishes span rows from event rows. Use a separate `span_kind` for the role.
- In `view.gleam`, render text badges in `waterfall_row`, the selected header and each ancestry node. Keep the component inspectable in Attributes. The kind already exists on the span and needs no duplicate attribute.

## Acceptance checks

1. Select both same-name rows by ID. The client shows `web`, the handler shows `hnefatafl`, and the selected ancestry agrees. Repeat after a live update and a cached reload.
2. Cover all five kinds, an unknown kind, missing components, older traces and event selection. Preserve failure markers, durations and collapse behavior.
3. At 390 px and desktop widths, verify that labels wrap, the selected operation stays readable and tabs do not cover the details. Use text so the distinction survives without color.

Please share the first Phos release tag containing the change so jst.dev can update its pinned dependency.
