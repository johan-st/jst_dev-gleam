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

Tap any node to inspect it. A new junction starts with zero attack range,
shield width and storage. It can grow all three independently.

- **Hold** a completed junction until three fields appear. Slide onto
  **Attack**, **Shield** or **Storage** and keep holding to spend incoming
  dots. Slide between fields to change the order. Lift or move out to stop.
  On touchscreens a short progress bar shows when the hold will start.
  The choices stay in place as you slide. A separate readout shows the
  active upgrade and its current value clear of your thumb. Holding the
  core shows its rising output and when power will resume.
  Dots already in flight finish their original job.
- **Tap** a button below the map for a fixed order. Attack costs 3 energy,
  Shield and Store cost 2 each. During construction you can queue one
  order to start when the junction connects. **Stop funding** keeps
  whatever has arrived. A node pauses its capabilities while upgrading.
- **Aim** lets you mark an enemy in range. Mark it again to return to the
  nearest target. **Destroy** asks before removing a friendly node, its
  conduits and dependent construction. Cores cannot be dismantled.

| Capability | First fixed order from zero | Use |
| --- | --- | --- |
| Attack | 200 range in all directions | A dot per 45° of rotation or part thereof, then 1 energy per shot |
| Shield | 100 reach on each side | Each dot of charge absorbs 3 enemy dots. Hits use up to 1.25 energy of charge |
| Storage | 2 energy of capacity | Saves surplus power and supplies work when production falls short |

Any amount of charge extends a shield across the field. Intercepting enemy
power or blocking a shot shortens it. A direct hit on the node costs both
HP and shield charge. At zero width nothing is blocked, even at the center.
Use Shield to recharge. There is no passive reset.

Hold a core to increase production. Lifting restarts it. To keep upgrading
hands-free, select **Upgrade** and then **Stop upgrade** to restart.
**Boost** restarts automatically after adding 4 output. A core spends
its entire output internally during upgrades.

Conduits grow automatically. Tap a line to compare **Push** with **Flow**.
Push starts at the core and splits evenly among completed, switched-on
lines. Each junction combines incoming push and splits it across its other
lines. With 4 output and two short one-slot lines, each starts with 2 push,
passes 1 onward and invests 10% of the remaining 1 in capacity per cycle.
The overflow falls as the line grows. Long trips reduce throughput.

Push ignores demand, stored power and interceptions. Even idle branches
grow. A loop carries each wave across each line once. Simultaneous opposed
pushes cancel. Actual dots still follow demand and pay the full cost of
work. Growth never closes a line or draws dots away from consumers.

An equal gain costs twice as much for each extra 4 output, 4 storage,
40 attack range, 40 shield reach per side or 2 conduit slots. The first
4 extra core output costs 6 energy, then 12, 24 and 48. The first extra
conduit slot costs the original length bill. Fractional gains count.
Upgrade speed depends on delivered power. There is no timer or level cap.

- A core shows production. Other nodes show the power available at that
  location. These values share the same supply and cannot be added together.
  A gold ring shows stored charge. An orange arc shows work on the current
  shot. Changing targets loses that work.
- Conduit labels show moving dots over capacity. The whole part limits
  the number of dots in transit and the fraction speeds up trips. A
  basic trip takes at least 0.8 seconds and covers up to 60 map units
  per tick. A dot waiting to hop holds its slot. Shorter hops can improve
  throughput. A ↗ next to the capacity means the line is growing.
- A live conduit crossing costs each side 1 energy and 1 slot per cycle.
  Tap the crossing to switch a line. Construction, upgrades and weapons
  share reachable power one dot at a time. Surplus that cannot be stored
  dissipates.
- Each unblocked hit takes 1 HP. Both sides fire before damage resolves.
  Five hits remove a junction and its conduits. Dots on lost routes
  disappear. Either side can build on the cleared site. Cores are unarmed
  and have 60 HP. Simultaneous core losses are a draw. Matches have no deadline.
- **Menu** includes rules, the host's spectator link, resignation and
  navigation. Live matches continue while you browse.

The computer may open with a forward gun or defend its core first. It
looks for safe firing positions, can extend its range to flank a defender
and can reconnect a cut supply line through an idle defensive gun.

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
still running after 12 and 24 minutes. For completed games it also reports how
often the first side to deal five core damage won, lost or drew, and how
often those five points went unanswered. Same-tick ties are counted
separately. One order can involve several taps.

### Local turns

Choose **Local turns** for two people sharing a device. This version stays
in the Lustre model while you navigate. Reload to return to setup.

The board uses the same gestures, prices, damage and ranges. On a
keyboard, focus **+**, press Enter, move with the arrows and press Enter
again to place a junction. The arrows follow screen orientation.

Releasing on a capability orders one fixed payment. Holding and releasing a
core starts its ongoing upgrade. Power is allocated once per turn. Each
slot carries up to 10 dots per turn. Lines widen at handoff. **Undo** restores the
previous plan. Switch lines before placing orders. **End turn** applies
the power spent on upgrades, completes funded builds, stores surplus,
resolves shots and hands the board to the other player. Interceptions
consume shield charge. Core upgrades persist until stopped.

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
