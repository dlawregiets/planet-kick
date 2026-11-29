# Planet Kick

A tiny multiplayer planet where you sprint into things and kick them into orbit.
Hold the kick to charge, release inside the green zone for a **PERFECT** hit.
Run speed + timing decide how far they go — every flight is real ballistics, so
longer hang time means more points for whoever kicked it.

> ## ⚠️ Vibe coded
>
> This was almost entirely written by an AI agent, directed by a human who said
> "funny sheep, wants to be kickable" and then argued with it about lerp. Nobody
> has audited it. There is no authentication (a browser token *is* your player),
> no anti-cheat, no rate limiting, no fuzzing, and the tests cover the physics
> and the snapshot filter, not the sockets. Expect weird edge cases, and read the
> code before you trust it with anything.
>
> **Run it on your LAN, or behind a VPN or a reverse proxy you control. Do not
> put it on the open internet.** No warranty, no support, no promises.

## Screenshots

![gameplay: running at a prop, charging the kick, kicking it into the sky and scoring](docs/screenshots/gameplay.gif)

Charging a kick, with the aim ring on the target and the bar running towards the green:

![holding the kick, the charge bar filling towards the green zone](docs/screenshots/charge.png)

The planet from orbit — that is the whole playfield:

![the whole planet seen from far above](docs/screenshots/planet.png)

## Run it

```bash
go run .                       # http://localhost:8080, players saved in ./planetkick.db
go run . -addr :9000 -seed 42
go run . -db /tmp/pk.db        # pick the sqlite file ("" = in memory)
```

Or with make: `make` (runs the server, `ADDR=:9000 SEED=42` to change),
`make build`, `make test`, `make race`, `make check` (gofmt + vet + tests + js).

Players are remembered: the browser keeps a random token in `localStorage`, and
the server looks up the name and total score for it. Refresh the page or
restart the server and you come back as the same animal with the same score.
First-timers get a random name like "Sneaky Capybara".

Two terminal windows or two devices on the same network: open the same URL.
`-seed` changes the planet's props (identical for everyone connected).

No build step, no npm. The client is plain ES modules and pulls three.js from
a CDN (`web/index.html` import map); the binary serves `./web` straight off
disk, so editing a `.js` file only needs a browser refresh.

## Controls

| Action | Keyboard | Touch |
| --- | --- | --- |
| Run | WASD / arrows | left stick |
| Jump | Space | JUMP |
| Kick (hold, release) | K / J / Shift | KICK |
| Spin the world | drag / Q E | drag |
| Zoom out (see the whole planet) | wheel / Z X | — |

## How it works

```
main.go                     HTTP + websocket hub, 30Hz tick, one snapshot broadcast
internal/game/game.go       authoritative sim: sphere walking, ballistics, kicks, score
internal/game/vec.go        the three vector ops it needs
web/src/main.js             loop, input -> server, smooth snapshots, HUD
web/src/view.js             three.js scene: planet, props, players, camera, popups
web/src/input.js            keyboard + touch
web/src/net.js              websocket with reconnect + the persistent player token
internal/store/store.go     Store interface + sqlite implementation (WAL, one writer)
```

- **Landscape.** The ground is a flat sphere: `terrainH` (Go, mirrored in
  `view.js`) is 0 everywhere except compact shallow bowls, and the bowls are
  what hold the lakes. There are no hills — the ground you stand on is
  `PlanetR + terrainH(dir)`, and `terrainH` never goes above 0. The sea is a
  translucent shell at `WaterLevel` (-0.55, below the flat ground, so only the
  bowls are wet); wading slows you to 55% speed, and props are only planted on
  dry ground.
- **Persistence.** `internal/store` is the only package that knows about a
  database. `main.go` holds a `*store.SQLite`; a different backend means a new
  type in that one file. Scores and kick stats are queued off the tick
  thread and written only when they change.
- **Smooth motion.** The client renders ~50ms behind the newest snapshot and
  interpolates between the two samples that bracket that instant. Sample times
  come from the snapshot's tick number, never from packet arrival: browsers hand
  websocket messages over in bursts, so arrival times 2ms apart pair with 31ms
  gaps and the position lurches twice per burst. The render clock speeds up and
  slows down to keep ~1.5 snapshots buffered, so a hitch changes the speed of
  time for a frame instead of teleporting everything.
- **Server authoritative.** Clients only send intent (`move` world direction,
  jump edge, kick held). Nothing is trusted.
- **Sphere physics.** Gravity is `GM/r²` toward the origin. Nothing is ever
  allowed past 80% of escape velocity at its current altitude, so whatever you
  kick always comes back. Grounded bodies snap to the surface and keep only
  tangent velocity, which is why you can run around the globe.
- **Animals** (sheep, pigs) wander: the server walks them along the surface at
  1.7 m/s, alternating between heading off in a random direction and stopping to
  graze. A heading into a lake is rejected, and the shoreline is checked every
  tick too, since one walk covers up to 13m — a dry animal stops at the water's
  edge, an animal kicked in swims on until it gets out. They stay on the ground,
  so the client swings their legs in diagonal pairs and turns them to face the
  way they walk: each prop update carries yaw (`y`) as well as position. Animals
  never respawn home, unlike kicked props.
- **Collision.** Trees, bushes, rocks and balls are solid (measured as a
  cylinder: a prop has to be within `TouchHeight` of your own height to count,
  otherwise one on the far side of the planet has a tangential gap of ~0 and
  looks like an obstacle). A contact cancels
  that tick's movement rather than redirecting it (sliding sent the player — and
  the camera bolted to them — whipping around a prop at running speed), so you
  stop dead and steer around. Push-out is capped at 0.25m/tick so a prop
  spawning on top of you cannot teleport you. Flowers, mushrooms and animals are
  walk-through: a hopping sheep should never body-block you.
- **Chain hits.** A kicked object (or player) that flies into anything else
  knocks it away and pays the kicker `40 + speed * 1.5`; the struck object gets
  no claim on the kick, so points never double up. One impact per body per 0.2s.
- **Reach** is 2.5m inside a ~63 degree cone. Props are measured to their
  *edge*, so a rock, ball or sheep you can see yourself touching is in range
  (a bush at full size reaches ~3.4m); players are measured centre to centre,
  so player-to-player distance is unchanged. 1.2m from the surface ignores the
  cone — running into something and releasing is always a hit, whichever way
  you are facing.
- **Hit boxes** on props are the collision radius, and they are generously
  padded: a tree stops you 0.92m from its trunk, a bush 1.2m. Players keep
  their 0.5m radius, so bodies do not block from further away than before.
- **Kick power** = `MaxKick * charge * (0.3 + 0.7 * run) * timing`. `timing` is
  1.5 inside the sweet spot, down to 0.45 for a half-charged tap. Holding the
  kick makes the bar ping-pong, so you can overshoot the green.
- **Aim cursor.** The server puts the current kick target in every snapshot
  (`tg` / `tp`), so the client can ring it before you even charge. Your own body
  gets a ground ring and a chevron that turns green in the perfect window.
- **Score** is granted when the kicked thing lands: `10 + hangTime * 35`.
  Kick a player and they ragdoll (client tumbles them by air time).

## Tests

```bash
go test ./...
```

The tests cover kick scaling, gravity, the orbit clamp (kicking something over
and over must still bring it down) and the snapshot's dirty-prop filter.

## Performance

Targeted at tablets, which are fill-rate bound:

- The canvas resolution adapts. It starts at `min(devicePixelRatio, 2)` and walks
  down `[2, 1.75, 1.5, 1.25, 1, 0.85, 0.75]` when the average frame time stays
  over 20ms for two 400ms windows. It never steps back up, so it cannot oscillate.
- Rendering follows the compositor's own cadence (no frame skipping), and
  MSAA is off: tile-based mobile GPUs pay for the extra samples in bandwidth.
  There is no scene fog (nothing in this scene was within its range).
- Toon materials are shared per colour — props used to create one material each
  (309 materials, now 26).
- HUD elements are cached and only written when their value changes; idle frames
  touch no DOM at all.
- `?stats` puts an fps / frame-ms / js-ms / buffer-size / draw-call readout in
  the corner. If `js` is small but fps is low, the device is GPU-bound; if `js`
  is large, it is CPU- or software-rendering bound.

## Capacity

- `MaxPlayers = 25`. Spawns are a Fibonacci spiral over the whole planet, nudged
  along their latitude if the spot is a lake, so the 25th player never appears
  inside the first (closest pair: ~13m).
- The simulation is not the limit: 25 players connected held a clean 30Hz at
  ~11% of one core (measured through the tick loop and every socket).
- Bandwidth is the limit. Every snapshot carries every player and goes to every
  client, so traffic grows with the square of the count: measured 2.7KB per
  snapshot, ~90KB/s per client, ~18Mbit/s in total at 25. Binary snapshots or
  nearby-only players would be the next move past that; on a LAN or tailnet it
  is nothing.
- The joined player is refused with `{"t":"full"}` and the browser says
  "server full" instead of retrying silently forever.
- Client draw calls grow with the crowd: 195 with one player, 464 with 25. Still
  fine on a real GPU; it is the number to watch on a weak tablet.

## Known shortcuts

- No client-side prediction: your own player is server state with smoothing, so
  input lag equals your ping. Fine on LAN, needs prediction + reconciliation for
  high latency.
- No player-vs-player collision: bodies pass through each other (props are
  solid, players are not).
- Two tabs share one token, so they share one saved score and the last writer
  wins. Kick the older session instead if that ever matters.
- Terrain height is a pure function duplicated on both sides — if you change it
  in `game.go`, change it in `view.js` too (the client has no heightmap).
- Player coats come from a fixed palette (no greens) so you never blend into the
  planet; `window.PK` in the console exposes the client state for poking at.
- Props respawn at their spawn point 12s after they come to rest.

## License

Apache License 2.0 — see [LICENSE](LICENSE). Copyright 2026 Doug Steigerwald.

three.js comes from a CDN rather than this repo; it is MIT licensed.
