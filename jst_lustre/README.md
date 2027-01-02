# jst_lustre

## Development

```sh
gleam run -m lustre/dev start  --tailwind-entry=./src/styles.css
gleam run -m lustre/dev build --minify  --tailwind-entry=./src/styles.css --outdir=../server/web/static
gleam test 

```

## Grid prototype

Open `/games/grid` for two players sharing a device. No account is needed.
The match stays in the Lustre model while you navigate. Reload to start over.

Pull from a powered node to anywhere on the field. Release on open ground
for a level 0 junction or on an existing node to connect. The **Node** tool
on the left (bottom on touch screens) uses the nearest powered source.
It also supports Enter, arrow keys and Enter to place.

- **Available** shows the most you can spend at each of your nodes now
  and how much the opponent can defend at each of theirs. These amounts
  share the same supply. Tap a target to see the paths and bottlenecks.
- **Production** shows output per turn. Each core makes 4. Levels 0–5
  produce 0, 4, 8, 12, 16 and 20. Check **Upgrade** to shut down a node
  for the turn. It can neither generate nor relay. The other nodes must
  deliver the new level in energy, so a change from 1 to 2 costs 2.
  Uncheck to cancel. **×** closes the selection and preserves the order.
- **Conduits** shows usable capacity. A new line carries 1. Retrace it
  to double capacity to 2, 4, 8 and beyond. It keeps its old capacity
  while upgrading. Parallel routes can carry more power together.
- Each new lane costs 0.01 energy per map unit, measured in a straight
  line and rounded to the nearest hundredth. The first lane includes
  its junction. Pulling 159 units costs 1.59, pulling 161 costs 1.61.
  A redraw adds as many lanes as the old capacity. Construction spends
  only what the source can supply. The turn estimate uses remaining
  supply now and fresh supply on later turns. Unfinished work continues
  on your turns, oldest first.
- At each orange **×**, Teal energy and Pink anti-energy cancel. Each
  network feeds 1 energy to its crossing line and loses 1 capacity there.
  Only completed supply lines with a free lane and power on both sides
  can cancel. Older routes take priority. A gray × is inactive. Friendly
  crossings, shared endpoints and violet attack lines are exempt.
  Tap × to switch your line off or on before issuing orders. Switching
  recalculates both networks and automatic work, even at zero power.
- **End turn** activates finished work and discards unused power.
  **Undo** restores the previous plan, including energy and capacity.
- **Overload** an opposing node by delivering 1 more than its network
  can defend there. If 5 is free, 3 can reach the target and it can
  defend with 10, you need 8 more at the target. Both sides can attack
  over a violet line. A captured generator becomes a junction and loses
  its previous supply lines. Capturing the opposing core wins.

For a quick opening, pull a short line and end your turn. On your next
turn upgrade the junction. The two sources now generate 8 combined, but
only 5 can reach either end of a basic line. Retrace the line to raise
that local limit to 6.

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
