# jst_lustre

## Development

```sh
gleam run -m lustre/dev start  --tailwind-entry=./src/styles.css
gleam run -m lustre/dev build --minify  --tailwind-entry=./src/styles.css --outdir=../server/web/static
gleam test 

```

## Grid prototype

Open `/games/grid` and choose **Play computer** to start as Teal, or
**Invite a friend** to share a private Pink seat. Guests can play without
an account. The host can share a separate read-only spectator link.
The match starts once both players have joined. Refreshing the same tab
reconnects to your seat while the match continues.

### Real time

The board fills the viewport. The active side starts at the bottom in
portrait and at the left in landscape. Rotation only changes the camera.
The game keeps the same 960 × 720 coordinates, distances and simulation state.
Spectators see Teal's perspective.

Pull from the core or the **+** handle to build a junction. Connect
friendly nodes by dragging one to another. Retrace a line to double its
capacity. Tap a node or conduit for its radial menu. The central **×**
dismisses it. A device is a permanent upgrade to a completed junction.

| Upgrade | Build cost | Operating cost | Effect |
| --- | ---: | ---: | --- |
| Shooter | 3 | 1 per shot | Fires at the nearest completed enemy in the orange lane, 200 units forward and 48 to either side |
| Shield | 2 | 1 per 3 power or 1.25 per shot | Projects a wall 100 units to either side of the generator, across the direction of attack |

- Shoot as soon as the capacitor can pay. A full shooter can fire twice.
  The first wall along a shot with enough charge blocks it. A generator
  cannot block shots aimed directly at itself. An unblocked
  hit takes 1 HP. Both sides fire before captures and damage are resolved.
  The moving tracer shows a shot that has already resolved.
- A shield spends charge as enemy dots reach its wall. One energy stops
  up to 3 across **all** such lines. Simultaneous lines split the available
  charge equally. Excess flows through. Idle and friendly lines cost nothing.
  Stored energy and work already paid for on the far side are safe.
- Drag around a wall tip to bypass it or widen the feed to overwhelm it.
  Orange sparks mark stopped power. Tap the conduit to compare power sent,
  stopped and delivered per cycle. A dashed wall has no charge or is under construction.
- Five hits capture a junction and remove its old lines, device, stored charge
  and attached work. The core has 60 HP. Simultaneous core losses are a draw.
  Matches aim for about four minutes and have no deadline.
- **10 dots = 1 energy.** The server tracks each dot. A core starts at 40
  dots per five seconds. Each level adds 40 up to 200. Only whole dots leave
  a source. Shield interceptions can reduce a dot in flight.
- Labels show **occupied slots / open slots**. A new line holds one dot.
  Each widening doubles the slots up to 32. Both directions share the limit.
  A trip takes at least half a second and covers up to 60 map units per
  100 ms tick. A dot waiting for its next hop holds its current slot.
  Shorter hops let junctions pass more dots along a long route.
- The number and gold ring on each junction show charge out of 2. Tap a
  line to see energy delivered over five seconds or a shooter for its recent
  input and firing rate. Work and devices receive power only on arrival.
- A junction costs 10 dots, plus 1 dot per 10 units of conduit. Round up
  once for the combined length of the new lanes. Construction has no range
  limit. A new line draws at the source. Widening closes the line in both
  directions and spends any dots already inside it on the bill. Either end
  can fund the rest. The line reopens only after full payment.
- A junction fitting a device can receive power but cannot relay it. A core
  upgrade requires another connected junction and consumes a full cycle
  of output (40, 80, 120 or 160 dots). The grid gets no new power from the
  upgrading core. Stored charge keeps devices running. Dots already in
  transit finish their trips.
- Each active conduit-to-conduit crossing cancels 1 unit and 1 lane on both sides. Tap the
  crossing to switch your line. Reachable builds, installations, shooters with
  targets and recharging shields share the remaining supply equally. A full or
  bottlenecked consumer releases its unused share. Spare generation precharges
  plain junctions and idle shooters. Plain junctions can supply other loads.
  Installed devices reserve their own charge.
- Use **Menu** to read the rules, share a spectator link as host, resign or
  return to Games. A live match keeps running while you browse.

The [Go owner](../server/games/grid/service.go) advances each live room at
10 ticks per second. It publishes snapshots over NATS at 5 Hz and after
accepted player orders. [The gateway](../server/web/grid.go) authenticates
the WebSocket. The browser sends intentions and interpolates movement.
JetStream keeps the latest checkpoint, command log and results for up to
24 hours. A room with no connected clients can release its worker after three
minutes. Resuming restores the checkpoint and simulates up to ten minutes
of missed play. Preview uses the machine's local storage, so a redeploy can clear it.

From `server/`, run `go test ./games/grid/...` for simulation, replay and
worker recovery tests. Set `GRID_DUELS=1` and run
`go test -count=1 -v ./games/grid/rules -run TestDuelBalance` for 1,000
seeded bot matches in mirrored pairs. The harness reports time to first shot,
match duration, seat results and games still running after 12 minutes.

### Local turns

Choose **Local turns** for two people sharing a device. This version stays
in the Lustre model while you navigate. Reload to return to setup.

The board uses the same gestures, prices, damage and ranges. On a
keyboard, focus **+**, press Enter, move with the arrows and press Enter
again to place a junction. The arrows follow screen orientation.

Power is allocated once per turn. Each slot carries up to 10 dots per
turn in this mode. Travel resolves at handoff. **Undo** restores the previous plan.
Choose core upgrades and switches before placing orders. Upgrading takes
one turn. **End turn** completes funded builds, charges existing capacitors,
resolves all shots the active side can afford and hands the board to the
other player. Each player sees their own core at the near edge.

The [power model](src/games/grid/power.gleam) uses integer hundredths
for generation, loads and flow. Junctions conserve current. A conduit
has a shared rating in either direction. Opposing currents at crossings
are explicit loads and reserve capacity before construction. The model
assumes a common voltage and omits resistance and voltage drop.

Run `gleam test` for [worked examples](test/grid_test.gleam) of the
[rules](src/games/grid.gleam), including crossings, rerouting and capture.

## Navigation

| Action | Address and browser history |
| --- | --- |
| Open a page, room, tab, linked message, trace, span or event | Push one entry per change. Back and Forward restore the destination. |
| Change dashboard filters or sorting | Replace the current URL so a refresh keeps the filters. |
| Leave a chat or delete the article or short link on screen | Replace the unavailable page with its list after success. |
| Redeem an invitation | Remove the secret fragment in place. |
| Review moves, switch rounds or return to live play | Replace the current URL. Back and Forward still move between pages, tabs and linked messages. |
| Scroll, edit a draft or receive a live move | Keep the current address and history. |

Game room links omit both replay fields for live play. `?round=2` follows the
last move in round 2. `?move=0` opens the starting position of the current
round. Selecting a past move writes both values, for example
`?round=2&move=5`, so a rematch cannot change what the link shows. A number
in a shared link pins that move even if it is currently the last one.
Tabs and linked messages retain these fields.

Define new destinations in [routes.gleam](src/routes.gleam). Give links and
`ui.Tab` a typed route. Use `navigate` for programmatic transitions and let
Modem report the location change. Resolve data and permissions in
[page.gleam](src/view/page.gleam) so a signed-out visit keeps the requested URL.

Add a canonical URL to [routes_test.gleam](test/routes_test.gleam) for every new
route or tab. `gleam test` checks the exported constructors and verifies that
each example formats and parses in both directions. Exercise refresh, Back,
Forward and warm switches in the corresponding Chrome suite.

### How routing evolved

- In 2024, `61e13ed` introduced Modem for initial loads and link navigation.
- In 2025, `e98f5a8` added typed routes. `164a676` restored slug and ID parsing
  independent of loaded articles. `d622176` added mouse-down navigation and
  `17ad028` served the SPA shell for deep links. After `9b5293f`, the two URL
  builders disagreed on whether Contact lived at `/notifications` or `/push-me`.
- In December 2026, `bceddce` unified initial and in-app navigation, including
  admin tabs. Game and Contact tabs kept local selections in `7144cda` and
  `93b7ed0`. Phos was embedded in Debug in `621c283` and at `/dashboard` in
  `2aec385`. Its Home link navigated inside the frame, leaving the outer URL
  unchanged. The parent now owns browser history for both embeds.

## Development Priorities

### High Priority
- [ ] Implement NATS article listening
- [ ] Add proper states for initial article meta and localStorage data loading
- [ ] Implement hash-based anchor scrolling

### Medium Priority
- [ ] Enable LocalStorage functionality
- [ ] Add retry mechanism for failed article fetches
- [ ] Improve error messages for article loading failures

### Low Priority
- [ ] Add timestamps to articles
- [ ] Implement progressive loading for article metadata

### Done

- Page type was a worse abstraction than Route. Recreate Route.
- article content should probably be RemoteData(List(Content), HttpError) to simplify states where we are loading or failed to load the content.

### Dismissed

- Consider: Route might need to be simplified to not contain the entire article. If the article does not yet exist we might be better off handling that in a page type or with the RemoteData(a,b) type.

```gleam

// CHECK "making impossible states impossible"-lecture again..
type ModelLoadState {
  NotLoaded
  LoadedFromLocalStorage(local_storage_model: Model)
  LoadedFromServer(server_model: Model)
  LoadedBoth(local_storage_model: Model, server_model: Model)

}

```
