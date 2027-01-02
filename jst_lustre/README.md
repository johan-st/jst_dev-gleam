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

Pull from a powered site or the **+** handle to build a junction. Connect
friendly sites by dragging one to another. A new junction costs 10 dots
plus one per 10 units of conduit, rounded up. Construction has no range
limit. Ten dots make one energy. A core starts at 40 dots per eight seconds.

After dragging, tap **Shooter**, **Shield** or **Accumulator** in the bottom
bar to choose a device in advance. You can also tap an unfinished junction
to open its radial menu. The device starts drawing power only when the line
and junction are complete. Ignore the choices to keep a plain junction.
Tap a shooter to see its range and target. Tap an enemy in range to give it priority and tap that target again
to return to automatic aim. **Actions** opens the shooter's radial menu.
Use **Convert** to replace a device for the new device's build cost.
The node keeps its upgrades and goes offline until paid. An accumulator
spends its own charge first. **Destroy** asks for confirmation before
removing a friendly site, its conduits and any dependent unfinished junctions.
Cores cannot be dismantled.

| Site | Build cost | Operation | Continuous upgrade |
| --- | ---: | --- | --- |
| Core | Starting site | Produces 4 energy per cycle initially | More generation with diminishing returns |
| Junction | 1 plus conduit | Relays power | Durability |
| Shooter | 3 | Nearest enemy in any direction within 200 units. One dot per 45° or part of a turn, then 1 energy per shot | More range |
| Shield | 2 | A wall extends 100 units to either side. Each dot stops 3 hostile dots. Blocking a shot costs 1.25 energy | Wider wall in both directions |
| Accumulator | 2 | Stores 2 energy initially and supplies other work | More storage |
| Conduit | Length in dots | Shares one slot across both directions initially | More slots and faster trips between whole slots |

Choose **Upgrade** on a site or line. Retracing a line also starts its
upgrade. The site goes offline and accepts a share of power until you tap
**Stop upgrade**. Every payment counts toward the next gain, including
fractions too small to display. There is no cap or upgrade timer. A core
uses its entire output internally. Accumulators can keep the rest of the
network running.

The cost of equal gains doubles as you invest. The first 4 extra core
output costs 6 energy. The next 4 costs 12, then 24, then 48. You can
stop anywhere on the curve. For E energy invested, the gain is
G = 4 × log₂(1 + E / 6).

- A core produces 4 + G energy per cycle.
- Other sites gain G / 2 HP. A shooter gains 10 × G range, a shield adds
  10 × G reach to each side, and an accumulator gains G storage. Conversion
  keeps the investment and its price curve.
- The first additional conduit slot costs the original line length bill.
  Each additional slot costs √2 times the previous one, so two more slots
  double the price of the next. Fractional slots follow the same curve.
  The simulation tracks payments in hundredths and dispatches whole dots.

**Boost** is a live shortcut for a continuous upgrade. It automatically
resumes service after the core gains 4 output per cycle or the conduit
doubles its current capacity, including fractional capacity. Check the price
before starting. The last dot may carry a small surplus. Tap the site
or line and choose **Stop upgrade** to finish earlier. The computer uses
these same orders. Boost shares available energy and never grants free work.

- Numbers show local supply, except for cores showing production and
  accumulators showing stored energy. Gold rings show how full each
  accumulator is. An orange arc shows work on the current shot. That
  work cannot power other tasks and is lost when the target changes.
- Conduit labels show moving dots over capacity. The whole part limits
  the number of dots in transit and the fraction speeds up trips. A
  basic trip takes at least 0.8 seconds and covers up to 60 map units
  per tick. A dot waiting to hop holds its slot. Shorter hops can improve
  throughput. While upgrading, both directions close. Dots already inside
  the line fund the upgrade and either end can supply it.
- A live conduit crossing costs each side 1 energy and 1 slot per cycle.
  Tap the crossing to switch a line. Construction, upgrades, shots and
  shield resets share reachable power one dot at a time. Only accumulators
  collect surplus. All other unused generation dissipates.
- A powered shield can intercept three dots across all hostile lines
  before it needs a dot to reset. A dashed wall is offline. Excess dots
  pass through. Shoot the emitter directly to bypass its own wall.
- Each unblocked hit takes 1 HP. Both sides fire before damage resolves.
  Five hits remove a basic junction, its equipment and attached conduits.
  Dots on lost routes disappear. Either side can build on the cleared site. Cores are unarmed and have 60 HP. Simultaneous core
  losses are a draw. Matches have no deadline.
- **Menu** includes rules, the host's spectator link, resignation and
  navigation. Live matches continue while you browse.

The [Go owner](../server/games/grid/service.go) advances each live room
in 160 ms ticks. It publishes snapshots over NATS after each simulation
step and accepted player order. [The gateway](../server/web/grid.go) authenticates
the WebSocket. The browser sends intentions and interpolates movement.
JetStream keeps the latest checkpoint, command log and results for up to
24 hours. A room with no connected clients can release its worker after three
minutes. Resuming restores the checkpoint and simulates up to ten minutes
of missed play. Preview uses the machine's local storage, so a redeploy can clear it.

From `server/`, run `go test ./games/grid/...` for simulation, replay and
worker recovery tests. Set `GRID_DUELS=1` and run
`go test -count=1 -v ./games/grid/rules -run TestDuelBalance` for 1,000
seeded bot matches in mirrored pairs. The harness reports time to first shot,
match duration, accepted orders per player per minute, seat results and games
still running after 12 minutes. One order can involve several taps.

### Local turns

Choose **Local turns** for two people sharing a device. This version stays
in the Lustre model while you navigate. Reload to return to setup.

The board uses the same gestures, prices, damage and ranges. On a
keyboard, focus **+**, press Enter, move with the arrows and press Enter
again to place a junction. The arrows follow screen orientation.

Power is allocated once per turn. Each slot carries up to 10 dots per
turn in this mode. Travel resolves at handoff. **Undo** restores the
previous plan. Switch lines before placing orders. **End turn** applies
the power spent on upgrades, completes funded builds, charges accumulators,
resolves shots and hands the board to the other player. Shields pay for
interceptions on the owner's next turn. Upgrade mode stays on across turns.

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
