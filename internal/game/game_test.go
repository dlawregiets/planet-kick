package game

import (
	"encoding/json"
	"math"
	"testing"
)

// newTestWorld gives one player at the north pole and one prop two units north
// of them, sitting on the surface.
func newTestWorld(t *testing.T) (*World, *Player, *Prop) {
	t.Helper()
	w := NewWorld(7)
	w.Props = nil
	p, err := w.AddPlayer("tester")
	if err != nil {
		t.Fatal(err)
	}
	up := p.up()
	north := facing(0, up)
	dir := up.Mul(math.Cos(2 / PlanetR)).Add(north.Mul(math.Sin(2 / PlanetR))).Norm()
	ring := dir.Mul(groundRadius(dir, PropR))
	pr := &Prop{
		Idx:   1,
		Kind:  "ball",
		Scale: 1,
		Spawn: ring,
		body:  body{pos: ring, radius: PropR, hitR: 0.36, solid: true, grounded: true, rest: 0.65},
	}
	w.Props = []*Prop{pr}
	return w, p, pr
}

func TestTimingMultRewardsTheSweetSpot(t *testing.T) {
	if timingMult(SweetLo) <= timingMult(SweetLo-0.01) {
		t.Fatal("crossing into the sweet spot must pay")
	}
	if timingMult(1) != 1.5 {
		t.Fatalf("full charge multiplier = %v", timingMult(1))
	}
	if timingMult(0) >= timingMult(0.5) {
		t.Fatal("multiplier should grow with charge")
	}
}

func TestKickPowerScalesWithRunAndTiming(t *testing.T) {
	speed := func(runFrac, charge float64) float64 {
		w, p, pr := newTestWorld(t)
		p.vel = facing(0, p.up()).Mul(runFrac * RunSpeed)
		p.Charge = charge
		w.doKick(p)
		return pr.vel.Len()
	}

	standStill := speed(0, SweetLo)
	sprinting := speed(1, SweetLo)
	if sprinting <= standStill*1.5 {
		t.Fatalf("running should matter a lot: still=%v sprint=%v", standStill, sprinting)
	}
	if mistimed := speed(1, 0.3); mistimed >= sprinting*0.7 {
		t.Fatalf("mistimed kick too strong: %v vs %v", mistimed, sprinting)
	}
	if sprinting > escapeAt(PlanetR) {
		t.Fatalf("kick exceeded the orbit clamp: %v > %v", sprinting, escapeAt(PlanetR))
	}
}

// A perfect sprinting kick should throw the prop far up and bring it back with
// points on the board, and repeated kicks in mid air must never launch anything
// out of the world.
func TestEverythingComesBackDown(t *testing.T) {
	w, p, pr := newTestWorld(t)
	p.vel = facing(0, p.up()).Mul(RunSpeed)
	p.Charge = 1
	w.doKick(p)

	if pr.grounded {
		t.Fatal("kick did not lift the prop")
	}

	dt := 1.0 / TickRate
	peak := 0.0
	landed := false
	for i := 0; i < TickRate*40; i++ {
		// hammer it in mid air a few times to try to push it past escape
		// velocity, but only while it is actually in kick range
		if !pr.grounded && i%40 == 0 && pr.pos.Sub(p.pos).Len() < KickRange {
			p.Charge = 1
			p.yaw = yawOf(pr.pos.Sub(p.pos).Rej(p.up()), p.up())
			w.doKick(p)
		}
		w.Step(dt)
		peak = math.Max(peak, pr.pos.Len()-PlanetR)
		if pr.grounded && i > 5 {
			landed = true
			break
		}
	}
	if !landed {
		t.Fatal("prop never came back down")
	}
	if peak < 10 {
		t.Fatalf("kick was not cartoonish enough, peak height %v", peak)
	}
	if p.Score <= 0 {
		t.Fatal("kicker scored nothing")
	}
}

// The kick is a reach plus a cone, with a point-blank exemption so that running
// past something does not lose it.
func TestKickReach(t *testing.T) {
	place := func(t *testing.T, dist float64, behind bool) bool {
		t.Helper()
		w, p, pr := newTestWorld(t)
		up := p.up()
		north := facing(0, up)
		dir := up.Mul(math.Cos(dist / PlanetR)).Add(north.Mul(math.Sin(dist / PlanetR))).Norm()
		if behind {
			dir = up.Mul(math.Cos(dist / PlanetR)).Sub(north.Mul(math.Sin(dist / PlanetR))).Norm()
		}
		pr.pos = dir.Mul(groundRadius(dir, PropR))
		_, id, _ := w.findTarget(p, north, up)
		return id == pr.Idx
	}

	if !place(t, 2.0, false) {
		t.Fatal("a prop 2m ahead should be kickable")
	}
	if place(t, 4.0, false) {
		t.Fatal("a prop 4m ahead should be out of reach")
	}
	if !place(t, 0.8, true) {
		t.Fatal("a prop you are standing on should be kickable from any side")
	}
	if place(t, 2.0, true) {
		t.Fatal("a prop 2m behind should not be kickable")
	}
}

// Objects are hit on their edge, players at their centre. A prop just past the
// plain reach is still in its hit box; another player there is not.
func TestTargetEdgePadding(t *testing.T) {
	at := func(up, north V3, dist float64) V3 {
		dir := up.Mul(math.Cos(dist / PlanetR)).Add(north.Mul(math.Sin(dist / PlanetR))).Norm()
		return dir.Mul(groundRadius(dir, PropR))
	}

	t.Run("prop", func(t *testing.T) {
		w, p, pr := newTestWorld(t)
		up := p.up()
		pr.pos = at(up, facing(0, up), KickRange+pr.hitR*0.5)
		if _, id, _ := w.findTarget(p, facing(0, up), up); id != pr.Idx {
			t.Fatalf("a prop %.2f past plain reach is inside its hit box", pr.hitR*0.5)
		}
		pr.pos = at(up, facing(0, up), KickRange+pr.hitR+0.2)
		if _, id, _ := w.findTarget(p, facing(0, up), up); id == pr.Idx {
			t.Fatal("a prop well past its edge must be out of reach")
		}

		// the point-blank rule is about running into things, not about a big
		// prop's radius: 1.5m behind you is still behind you
		behind := up.Mul(math.Cos(1.5 / PlanetR)).Sub(facing(0, up).Mul(math.Sin(1.5 / PlanetR))).Norm()
		pr.pos = behind.Mul(groundRadius(behind, PropR))
		pr.hitR = 0.94 // full size bush
		if _, id, _ := w.findTarget(p, facing(0, up), up); id == pr.Idx {
			t.Fatal("kicked a prop 1.5m behind us")
		}
	})

	t.Run("player", func(t *testing.T) {
		w, p, _ := newTestWorld(t)
		w.Props = nil
		up := p.up()
		north := facing(0, up)
		q, err := w.AddPlayer("other")
		if err != nil {
			t.Fatal(err)
		}
		put := func(dist float64) {
			dir := up.Mul(math.Cos(dist / PlanetR)).Add(north.Mul(math.Sin(dist / PlanetR))).Norm()
			q.pos = dir.Mul(groundRadius(dir, q.radius))
		}
		put(KickRange - 0.3)
		if _, id, _ := w.findTarget(p, north, up); id != q.ID {
			t.Fatal("a player inside the reach should be kickable")
		}
		put(KickRange + 0.3)
		if _, id, _ := w.findTarget(p, north, up); id == q.ID {
			t.Fatal("player reach must stay the plain centre distance")
		}
	})
}

// A solid prop is an obstacle: walking into a tree must not slide you through.
func TestSolidPropsBlockThePlayer(t *testing.T) {
	w, p, _ := newTestWorld(t)
	w.Props = nil
	up := p.up()
	north := facing(0, up)
	dir := up.Mul(math.Cos(2 / PlanetR)).Add(north.Mul(math.Sin(2 / PlanetR))).Norm()
	pos := dir.Mul(groundRadius(dir, PropR))
	tree := &Prop{
		Idx: 2, Kind: "tree", Scale: 1, Spawn: pos,
		body: body{pos: pos, radius: PropR, hitR: 0.4, solid: true, grounded: true},
	}
	w.Props = []*Prop{tree}

	for i := 0; i < TickRate*2; i++ {
		w.SetInput(p.ID, Input{Move: north})
		w.Step(1.0 / TickRate)
	}
	gap := p.pos.Sub(tree.pos).Rej(p.up()).Len()
	if gap < p.hitR+tree.hitR-0.05 {
		t.Fatalf("walked into the tree: gap %v, want >= %v", gap, p.hitR+tree.hitR)
	}

	// Pressing into it must be dead still: any per-tick correction here reads
	// as the camera shaking, because the camera is bolted to the player.
	still := p.pos
	for i := 0; i < 30; i++ {
		w.SetInput(p.ID, Input{Move: north})
		w.Step(1.0 / TickRate)
		if d := p.pos.Sub(still).Len(); d > 0.02 {
			t.Fatalf("player drifted %v while pressed against the tree", d)
		}
	}
}

// A prop far away along the radial axis (the other side of the planet, or
// straight below you) must never block movement. This used to pin the player in
// place until they jumped, because only the tangential gap was measured.
func TestDistantPropsDoNotBlock(t *testing.T) {
	for _, tc := range []struct {
		name string
		pos  func(up V3) V3
	}{
		{"antipode", func(up V3) V3 {
			back := up.Mul(-1)
			return back.Mul(groundRadius(back, PropR))
		}},
		{"straight below", func(up V3) V3 {
			return up.Mul(groundRadius(up, PropR) - 4)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, p, _ := newTestWorld(t)
			up := p.up()
			pos := tc.pos(up)
			w.Props = []*Prop{{
				Idx: 2, Kind: "tree", Scale: 1, Spawn: pos,
				body: body{pos: pos, radius: PropR, hitR: 0.4, solid: true, grounded: true},
			}}

			start := p.pos
			north := facing(0, up)
			for i := 0; i < TickRate; i++ {
				w.SetInput(p.ID, Input{Move: north})
				w.Step(1.0 / TickRate)
			}
			if moved := p.pos.Sub(start).Len(); moved < 5 {
				t.Fatalf("player was pinned by a distant prop: moved %v", moved)
			}
		})
	}
}

// A kicked object flying into another object launches it and pays the kicker.
func TestChainHitPuntsAndScores(t *testing.T) {
	w, p, a := newTestWorld(t)
	up := p.up()
	north := facing(0, up)

	// both bodies hang 3m up, so gravity acts on them equally and only the
	// impact matters: the ball is aimed straight at a mushroom 2m away
	a.pos = up.Mul(groundRadius(up, PropR) + 3).Add(north.Mul(1.5))
	a.grounded = false
	a.lastKick = p.ID

	dir := up.Mul(math.Cos(3.5 / PlanetR)).Add(north.Mul(math.Sin(3.5 / PlanetR))).Norm()
	bpos := dir.Mul(groundRadius(dir, PropR) + 3)
	b := &Prop{
		Idx: 2, Kind: "mushroom", Scale: 1, Spawn: bpos,
		body: body{pos: bpos, radius: PropR, hitR: 0.3},
	}
	a.vel = bpos.Sub(a.pos).Norm().Mul(22)
	w.Props = []*Prop{a, b}

	before := p.Score
	for i := 0; i < TickRate*3; i++ {
		w.Step(1.0 / TickRate)
		if b.vel.Len() > 5 {
			break
		}
	}
	if b.vel.Len() < 5 {
		t.Fatalf("the flying ball never knocked the mushroom (v=%v)", b.vel.Len())
	}
	if p.Score <= before {
		t.Fatal("chain hit paid nothing")
	}
}

// Animals amble around on their own, feet on the ground, and never wander into
// a lake.
func TestAnimalsWalk(t *testing.T) {
	w := NewWorld(3)
	var sheep *Prop
	for _, pr := range w.Props {
		if pr.animal {
			sheep = pr
			break
		}
	}
	if sheep == nil {
		t.Fatal("no animals on the planet")
	}

	start := sheep.pos
	walked := 0.0
	yaws := map[float64]bool{}
	for i := 0; i < TickRate*60*5; i++ { // five simulated minutes
		before := sheep.pos
		w.Step(1.0 / TickRate)
		if !sheep.grounded {
			t.Fatal("an animal left the ground while walking")
		}
		if inWater(sheep.up()) {
			t.Fatalf("an animal walked into a lake at tick %d", i)
		}
		yaws[math.Round(sheep.yaw*1000)] = true
		walked += sheep.pos.Sub(before).Len()
	}
	if walked < 2 {
		t.Fatalf("animal barely moved in five minutes: %v", walked)
	}
	if len(yaws) < 2 {
		t.Fatal("an animal never turned toward a new heading")
	}
	if sheep.pos.Sub(start).Len() < 1 {
		t.Fatal("animal wandered away then came back without walking anywhere")
	}
	if math.Abs(sheep.pos.Len()-groundRadius(sheep.up(), PropR)) > 0.05 {
		t.Fatalf("animal is floating or sunk: r=%v", sheep.pos.Len())
	}
}

// An animal kicked into a lake has to keep walking, or the shoreline rule
// leaves it standing there forever.
func TestWetAnimalKeepsWalking(t *testing.T) {
	w := NewWorld(3)
	var wet V3
	found := false
	for i := 0; i < 4000 && !found; i++ {
		d := V3{w.rng.Float64() - 0.5, w.rng.Float64() - 0.5, w.rng.Float64() - 0.5}.Norm()
		if terrainH(d) < WaterLevel-0.3 {
			wet, found = d, true
		}
	}
	if !found {
		t.Skip("no lake on this planet")
	}
	pr := &Prop{
		Kind: "sheep", animal: true, walking: true, walkT: 5, heading: facing(0, wet),
		body: body{pos: wet.Mul(groundRadius(wet, PropR)), radius: PropR, hitR: 0.62, grounded: true},
	}
	w.walkAnimal(pr, wet, 1.0/TickRate)
	if !pr.walking || pr.vel.Len() < 0.5 {
		t.Fatal("a wet animal stopped dead in the lake")
	}
}

// Every player gets their own patch of planet, and never a lake.
func TestSpawnsSpreadOut(t *testing.T) {
	w := NewWorld(1)
	for i := 0; i < MaxPlayers; i++ {
		if _, err := w.AddPlayer(""); err != nil {
			t.Fatalf("player %d: %v", i+1, err)
		}
	}
	closest := math.Inf(1)
	for i, a := range w.order {
		pa := w.Players[a]
		if inWater(pa.up()) {
			t.Fatalf("player %d spawned in a lake", a)
		}
		for _, b := range w.order[i+1:] {
			if d := pa.pos.Sub(w.Players[b].pos).Len(); d < closest {
				closest = d
			}
		}
	}
	if closest < 8 {
		t.Fatalf("the two closest spawns are %.1fm apart, they want to be spread", closest)
	}
}

func TestWorldFillsUp(t *testing.T) {
	w := NewWorld(1)
	for i := 0; i < MaxPlayers; i++ {
		if _, err := w.AddPlayer(""); err != nil {
			t.Fatalf("player %d: %v", i+1, err)
		}
	}
	if _, err := w.AddPlayer(""); err != ErrFull {
		t.Fatalf("player %d: got %v, want ErrFull", MaxPlayers+1, err)
	}
}

func TestGravityPullsBodiesDown(t *testing.T) {
	w, p, _ := newTestWorld(t)
	p.pos = p.up().Mul(PlanetR + 20)
	p.grounded = false
	start := p.pos.Len()
	for i := 0; i < TickRate; i++ {
		w.Step(1.0 / TickRate)
	}
	if p.pos.Len() >= start-3 {
		t.Fatalf("gravity is not pulling: %v -> %v", start, p.pos.Len())
	}
}

// The height field is duplicated in the client, so pin its shape here.
func TestTerrainShape(t *testing.T) {
	lo, hi, wet, n := 1e9, -1e9, 0, 0
	for i := 0; i < 200; i++ {
		for j := 0; j < 100; j++ {
			z := 1 - 2*(float64(i)+0.5)/200.0
			a := 2 * math.Pi * float64(j) / 100.0
			r := math.Sqrt(1 - z*z)
			h := terrainH(V3{r * math.Cos(a), z, r * math.Sin(a)})
			lo, hi = math.Min(lo, h), math.Max(hi, h)
			if h < WaterLevel {
				wet++
			}
			n++
		}
	}
	// flat ground (0) with bowl-shaped lakes, never a hill
	if hi > 0.001 || lo < -2 {
		t.Fatalf("terrain out of range: %v..%v", lo, hi)
	}
	if frac := float64(wet) / float64(n); frac < 0.03 || frac > 0.4 {
		t.Fatalf("water should cover some but not most of the planet, got %.2f", frac)
	}
	if terrainH(V3{0, 1, 0}) != 0 {
		t.Fatal("spawn pole must be flat, dry ground")
	}
}

func TestSnapshotOnlySendsMovedProps(t *testing.T) {
	w, _, pr := newTestWorld(t)
	if s := w.Snapshot(); len(s.O) != 0 {
		t.Fatalf("static props should not be sent, got %d", len(s.O))
	}
	pr.vel = V3{0, 0, 0}
	pr.pos = pr.pos.Mul(1.0001)
	pr.dirty = true
	if s := w.Snapshot(); len(s.O) != 1 {
		t.Fatalf("moved prop missing from snapshot: %d", len(s.O))
	}
	if s := w.Snapshot(); len(s.O) != 0 {
		t.Fatal("dirty flag was not cleared")
	}
}

// Kicks are counted against other players: one for the kicker, one for the
// target, and only ever one way round.
func TestKickCountersCountPlayers(t *testing.T) {
	w, p, _ := newTestWorld(t)
	w.Props = nil
	up := p.up()
	north := facing(0, up)
	q, err := w.AddPlayer("other")
	if err != nil {
		t.Fatal(err)
	}
	dir := up.Mul(math.Cos(1.5 / PlanetR)).Add(north.Mul(math.Sin(1.5 / PlanetR))).Norm()
	q.pos = dir.Mul(groundRadius(dir, q.radius))

	p.Charge = 1
	w.doKick(p)
	if p.Kicks != 1 || q.Kicked != 1 {
		t.Fatalf("kicker=%d target=%d, want 1/1", p.Kicks, q.Kicked)
	}
	if q.Kicks != 0 || p.Kicked != 0 {
		t.Fatalf("the counters ran both ways: kicker kicked=%d target kicks=%d", p.Kicked, q.Kicks)
	}

	// and they travel to the client with the rest of the player state
	var got PState
	for _, st := range w.Snapshot().P {
		if st.I == p.ID {
			got = st
		}
	}
	if got.Ks != 1 || got.Kd != 0 {
		t.Fatalf("wire state ks=%d kd=%d, want 1/0", got.Ks, got.Kd)
	}
}

// Kicking a rock or a sheep is not a duel, and a whiff is not a kick at all.
func TestKickingPropsAndAirDoNotCount(t *testing.T) {
	w, p, pr := newTestWorld(t)
	p.Charge = 1
	w.doKick(p)
	if pr.vel.Len() == 0 {
		t.Fatal("setup: the prop should have been kicked")
	}
	if p.Kicks != 0 || p.Kicked != 0 {
		t.Fatalf("prop kick counted as a duel: %d/%d", p.Kicks, p.Kicked)
	}

	w.Props = nil
	w.doKick(p) // nothing in reach
	if p.Kicks != 0 || p.Kicked != 0 {
		t.Fatalf("whiff counted as a duel: %d/%d", p.Kicks, p.Kicked)
	}
}

// A hostile or broken client can send any float the JSON decoder accepts. The
// sim must stay finite and the snapshot must keep marshalling, or one bad
// message stops the broadcast to every client.
func TestExtremeInputStaysFinite(t *testing.T) {
	w, p, _ := newTestWorld(t)
	w.Props = nil
	for i := 0; i < 300; i++ {
		w.SetInput(p.ID, Input{Move: V3{X: 1e308, Y: 1e308, Z: -1e308}, Kick: i%60 == 0})
		w.Step(1.0 / TickRate)
		if l := p.pos.Len(); math.IsNaN(l) || math.IsInf(l, 0) {
			t.Fatalf("tick %d: position went non-finite: %+v", i, p.pos)
		}
	}
	if _, err := json.Marshal(w.Snapshot()); err != nil {
		t.Fatalf("snapshot does not marshal after extreme input: %v", err)
	}
}
