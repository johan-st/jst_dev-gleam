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
The clock starts once both players have joined. Refreshing the same tab
reconnects to your seat while the match continues.

### Real time

Pull from your core to open ground. Retrace the conduit to double its
capacity and drag from the finished junction to the enemy core. Tap the
target to compare your reach with the required power. Deliver 5 in one
overload to win. A charged junction can make up the difference between
the starting core's 4 and the 5 you need.

- Both sides play continuously. Energy and conduit ratings are per 5 seconds.
  Builds share power automatically. Spare current charges junctions up to 2.
  The map shows what could be delivered to each node in a cycle. These
  amounts share supply and cannot be added together.
- Core upgrades require one more connected junction per level. Upgrading
  stops generation and construction for 8 seconds. Junctions keep their
  stored defense. Cores always defend with 4.
- An overload commits your network for 5 seconds. The target and required
  power are fixed at launch. Capturing a junction severs its old supply.
  Simultaneous core hits and the 5-minute timeout are draws.

The [Go owner](../server/games/grid/service.go) advances each live room at
10 ticks per second. It publishes snapshots over NATS at 5 Hz and after
accepted player orders. [The gateway](../server/web/grid.go) authenticates
the WebSocket. The browser sends intentions and interpolates movement.
JetStream keeps the latest checkpoint, command log and results for up to
24 hours. Preview uses the machine's local storage, so a redeploy can clear it.

From `server/`, run `go test ./games/grid/...` for simulation, replay and
worker recovery tests. Set `GRID_DUELS=1` and run
`go test -count=1 -v ./games/grid/rules -run TestDuelBalance` for 1,000
seeded bot matches.

### Local turns

Choose **Local turns** for two people sharing a device. This version stays
in the Lustre model while you navigate. Reload to return to setup.

Pull from a powered node to anywhere on the field. Release on open ground
for a level 0 junction or on an existing node to connect. The **Junction** tool
on the left (bottom on touch screens) uses the nearest powered source.
It also supports Enter, arrow keys and Enter to place.

- **Available** shows how much you can spend at each of your nodes now
  and how much the opponent can defend at each of theirs. These values
  share the same supply. Tap a node to preview routes and bottlenecks.
- **Capacitors** hold up to 2 energy per junction. Gold rings show each
  balance. Construction and attacks use core power first, then draw from
  reachable capacitors, respecting every conduit’s remaining capacity.
  The core and stored energy have separate readouts. Tap a junction to
  check its balance and predicted gain.
- **Charging** happens at the end of your turn. Only spare core production
  charges capacitors. It splits evenly among completed junctions over
  unused lanes, redistributing any excess. Newly built junctions start
  empty. They can first charge at the end of your next turn.
- **Flow** shows current / usable capacity. It only animates real loads.
  **Conduits** shows usable capacity alone. New lines carry 1 per turn.
  Retrace a line to double capacity to 2, 4, 8 and beyond. The old
  capacity stays available until the upgrade finishes.
- **Construction** costs 0.01 energy per map unit per new lane, rounded
  to the nearest hundredth. A new junction adds 1. Pulling 159 units
  to a new junction costs 2.59, pulling 161 costs 2.61. There is no
  maximum length. Long lines take more turns to build and to widen.
- **Sharing** applies to all unfinished work, including any orders you
  add this turn. Each project gets an equal share where its supply path
  permits. Spare energy goes to other projects. An indivisible hundredth
  goes to the older order. The preview estimates turns assuming current
  routes and demand. To build in sequence, let the first project finish
  before starting the second.
- **Generation** starts at 4 per turn. Only your core produces energy.
  Before placing orders, tap it and check **Upgrade** to increase output
  to 8, 12, 16 or 20. These steps require 1, 2, 3 or 4 connected junctions,
  respectively. Each needs a live route from the core before construction.
  Upgrading takes the whole turn. Work, charging and crossings pause. Each
  junction defends with its own stored charge through your rival’s turn.
  The core restarts on your next turn. Uncheck to cancel or use **×** to
  close the selection while keeping the upgrade.
- **Crossings** marked with an orange **×** consume 1 energy and 1
  capacity from each side. Both completed lines must have power and a
  free lane. Older crossings resolve first. Gray crossings are inactive.
  Friendly crossings, shared endpoints and violet attack lines are exempt.
  Tap × to switch your line off or on before issuing orders.
- **End turn** charges capacitors, discards surplus power and activates
  finished work. **Undo** restores the previous plan, including charge.
- **Overload** a junction by delivering 1 more than its incoming core
  power plus its local charge. Start attacks at junctions. A violet line
  between junctions works both ways. A core can only receive attacks.
  Capturing a junction destroys its charge, cuts its old supply lines
  and cancels attached work. Delivering 5 to the opposing core in one
  turn wins at any level. For example, a junction fed by a capacity-4
  line can send 4 fresh plus 1 stored down a capacity-8 attack line.

For a quick opening, pull a 200-unit line from your core. The first
junction plus its line cost 3. Add a second 200-unit branch this turn
and both builds receive 2 each. End your turn with just the first branch
to have a usable junction and the option to upgrade on your next turn.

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
