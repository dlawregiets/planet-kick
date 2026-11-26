// Package game holds the authoritative simulation: a small spherical planet
// where everything kickable flies a ballistic arc and tumbles back down.
package game

import (
	"errors"
	"fmt"
	"math"
	"math/rand"
)

const (
	PlanetR     = 30.0 // planet radius, world units ~ metres
	SurfaceG    = 30.0 // gravity at the surface
	TickRate    = 30   // server ticks per second
	RunSpeed    = 9.0  // top run speed
	AirControl  = 6.0  // how hard you can steer while flying (m/s^2)
	JumpSpeed   = 11.0 // upward pop off the ground
	KickRange   = 2.5  // reach of a kick: you have to be right up against it
	KickCone    = 0.45 // cos of the half angle of the kick cone
	KickTouch   = 1.2  // inside this range you are standing on it, facing is free
	MaxKick     = 30.0 // kick speed at full charge, full sprint, perfect timing
	ChargeTime  = 0.9  // seconds empty -> full (the bar ping-pongs)
	SweetLo     = 0.85 // charge above this is a perfect kick
	StunTime    = 0.45 // can't act right after landing
	RespawnT    = 12.0 // props pop back to where they grew after this long
	PlayerR     = 0.9  // body height above surface
	PlayerHitR  = 0.5  // collision radius of a player
	TouchHeight = 2.0  // props further than this above/below you are not underfoot
	ChainBase   = 40   // points for knocking one moving object into another
	PropR       = 0.4
	MaxPlayers  = 25
	WaterLevel  = -0.55 // sea level: below the flat ground, inside the bowls
	WaterSpeed  = 0.55  // movement multiplier while wading
)

var (
	gravConst = SurfaceG * PlanetR * PlanetR // GM
)

// terrainH is how far the ground dips below the base sphere at a unit
// direction. It is 0 almost everywhere: the planet is a flat ball, with shallow
// bowls that hold the lakes. The client mirrors this exactly
// (web/src/view.js terrainH); keep the constants in sync.
func terrainH(d V3) float64 {
	n := math.Sin(d.X*3.9+0.7)*math.Cos(d.Y*3.3-0.3) +
		0.55*math.Sin(d.Z*5.4+1.9)*math.Cos(d.X*6.1+0.4) +
		0.3*math.Sin(d.Y*8.3+2.2)*math.Sin(d.Z*7.1-1.1)
	// only the deepest noise areas dip, so lakes are compact bowls, not basins
	return -math.Min(1.4, math.Max(0, (-n-0.6)*1.7))
}

// groundRadius is the distance from the planet centre at which a body of the
// given radius rests under direction dir (dir must be unit length).
func groundRadius(dir V3, radius float64) float64 {
	return PlanetR + terrainH(dir) + radius
}

func inWater(dir V3) bool { return terrainH(dir) < WaterLevel }

// escapeAt is the speed at which a body at radius r would leave the planet
// forever. Kicks are clamped below it so nothing ever gets lost in space.
func escapeAt(r float64) float64 { return math.Sqrt(2 * gravConst / r) }

var (
	ErrFull = errors.New("world is full")
)

// Input is one client intent sample. Move is a world-space direction; the
// server projects it onto the surface tangent so the client never has to know
// about sphere frames.
type Input struct {
	Move V3
	Jump bool // one-shot per tick
	Kick bool // held down
}

// body is the shared physics state of a player or a prop.
type body struct {
	pos      V3
	vel      V3
	yaw      float64
	radius   float64 // height of the body centre above the ground
	hitR     float64 // collision radius, for bumping into things
	solid    bool    // blocks bodies walking into it
	grounded bool
	airT     float64 // seconds in the air (drives tumble + score)
	lastKick int     // player who last kicked it
	hitTick  uint64  // tick of the last chain hit, so one hit pays once
	rest     float64 // bounciness on landing
}

func (b *body) up() V3 { return b.pos.Norm() }

type Player struct {
	ID     int
	Name   string
	Score  int
	Kicks  int // times this player kicked another player
	Kicked int // times another player kicked this one
	Stun   float64
	Charge float64
	dir    float64 // charge bar direction, +1 up -1 down
	kick   bool    // was holding kick last tick
	in     Input
	body
}

type Prop struct {
	Idx     int
	Kind    string
	Scale   float64
	Spawn   V3
	animal  bool // wanders around on its own
	walking bool
	walkT   float64
	heading V3
	settleT float64
	dirty   bool // moved since the last broadcast
	body
}

// Event is a one-tick spark for the client: popups and effects.
type Event struct {
	K  string     `json:"k"` // kick | perfect | score | whiff
	P  [3]float64 `json:"p"`
	V  float64    `json:"v,omitempty"`
	ID int        `json:"id,omitempty"` // kicker
	O  int        `json:"o"`            // what got kicked (prop index or player id)
	Pl bool       `json:"pl,omitempty"` // O refers to a player
}

type World struct {
	T       float64
	Tick    uint64
	Players map[int]*Player
	order   []int
	Props   []*Prop
	Events  []Event
	nextID  int
	rng     *rand.Rand
}

// NewWorld generates a seeded planet. Both the shape and the props come from
// the server, so clients only ever render what they are told.
func NewWorld(seed int64) *World {
	w := &World{
		Players: map[int]*Player{},
		rng:     rand.New(rand.NewSource(seed)),
		nextID:  1, // 0 means "nobody kicked it"
	}
	w.genProps()
	return w
}

// --- planet frames -------------------------------------------------------
// yaw is measured on the tangent plane: 0 points north, +pi/2 points east.
// The client uses the exact same formulas so facing and prop orientation agree.

func frame(up V3) (east, north V3) {
	ref := V3{0, 1, 0}
	if math.Abs(up.Y) > 0.99 {
		ref = V3{1, 0, 0}
	}
	east = ref.Cross(up).Norm()
	north = up.Cross(east).Norm()
	return
}

func facing(yaw float64, up V3) V3 {
	east, north := frame(up)
	return north.Mul(math.Cos(yaw)).Add(east.Mul(math.Sin(yaw)))
}

func yawOf(dir, up V3) float64 {
	east, north := frame(up)
	return math.Atan2(dir.Dot(east), dir.Dot(north))
}

// --- props ---------------------------------------------------------------

var propKinds = []struct {
	kind   string
	n      int
	animal bool
	rest   float64
	hitR   float64 // collision radius at scale 1
	solid  bool    // small things you are meant to run through
}{
	{"tree", 26, false, 0, 0.42, true},
	{"bush", 20, false, 0.15, 0.72, true},
	{"rock", 14, false, 0, 0.6, true},
	{"mushroom", 18, false, 0.2, 0.32, false},
	{"flower", 26, false, 0.1, 0.2, false},
	{"ball", 8, false, 0.65, 0.48, true},
	{"sheep", 6, true, 0, 0.62, false},
	{"pig", 6, true, 0, 0.58, false},
}

func (w *World) genProps() {
	var dirs []V3
	for _, pk := range propKinds {
		for i := 0; i < pk.n; i++ {
			dir, ok := w.freeSpot(dirs)
			if !ok {
				continue
			}
			dirs = append(dirs, dir)
			s := 0.8 + w.rng.Float64()*0.5
			w.Props = append(w.Props, &Prop{
				Idx:    len(w.Props) + 1, // 0 means "no target" on the wire
				Kind:   pk.kind,
				Scale:  s,
				Spawn:  dir.Mul(groundRadius(dir, PropR)),
				animal: pk.animal,
				walkT:  w.rng.Float64() * 3,
				body: body{
					pos:      dir.Mul(groundRadius(dir, PropR)),
					yaw:      w.rng.Float64() * 2 * math.Pi,
					radius:   PropR,
					hitR:     pk.hitR * s,
					solid:    pk.solid,
					grounded: true,
					rest:     pk.rest,
				},
			})
		}
	}
}

// freeSpot picks a surface direction that is away from the spawn pole and from
// props already placed.
func (w *World) freeSpot(taken []V3) (V3, bool) {
	for attempt := 0; attempt < 40; attempt++ {
		z := w.rng.Float64()*2 - 1
		a := w.rng.Float64() * 2 * math.Pi
		r := math.Sqrt(math.Max(0, 1-z*z))
		dir := V3{r * math.Cos(a), z, r * math.Sin(a)}
		if dir.Y > 0.9 { // keep the spawn hill clear
			continue
		}
		if terrainH(dir) < WaterLevel+0.12 { // nothing grows in the lake
			continue
		}
		ok := true
		for _, t := range taken {
			if t.Dot(dir) > math.Cos(3.0/PlanetR*2) { // ~2-3 units apart
				ok = false
				break
			}
		}
		if ok {
			return dir, true
		}
	}
	return V3{}, false
}

// --- players -------------------------------------------------------------

func (w *World) AddPlayer(name string) (*Player, error) {
	if len(w.Players) >= MaxPlayers {
		return nil, ErrFull
	}
	id := w.nextID
	w.nextID++
	if name == "" {
		name = fmt.Sprintf("player %d", id)
	}
	a := float64(id) * 2.4
	up := V3{math.Cos(a) * 0.12, 1, math.Sin(a) * 0.12}.Norm()
	p := &Player{
		ID:   id,
		Name: name,
		body: body{
			pos:      up.Mul(groundRadius(up, PlayerR)),
			radius:   PlayerR,
			hitR:     PlayerHitR,
			solid:    true,
			grounded: true,
		},
	}
	w.Players[id] = p
	w.order = append(w.order, id)
	w.SpawnPlayer(p)
	return p, nil
}

func (w *World) RemovePlayer(id int) {
	if _, ok := w.Players[id]; !ok {
		return
	}
	delete(w.Players, id)
	for i, v := range w.order {
		if v == id {
			w.order = append(w.order[:i], w.order[i+1:]...)
			break
		}
	}
	// Nobody keeps credit for a kick by a player that left.
	for _, pr := range w.Props {
		if pr.lastKick == id {
			pr.lastKick = 0
		}
	}
}

// spawnDir is a fixed point in a Fibonacci spiral over the planet: evenly
// spread at any count, so 25 players do not all land on the same hill.
func spawnDir(id int) V3 {
	const golden = 2.399963229728653 // radians, keeps every neighbour apart
	z := 1 - 2*(float64(id%MaxPlayers)+0.5)/MaxPlayers
	a := float64(id) * golden
	r := math.Sqrt(math.Max(0, 1-z*z))
	return V3{r * math.Cos(a), z, r * math.Sin(a)}
}

func (w *World) SpawnPlayer(p *Player) {
	up := spawnDir(p.ID)
	// a lake is no place to appear: slide along the latitude circle until dry
	for k := 0; k < 8 && inWater(up); k++ {
		a := 0.37
		up = V3{up.X*math.Cos(a) - up.Z*math.Sin(a), up.Y, up.X*math.Sin(a) + up.Z*math.Cos(a)}
	}
	p.pos = up.Mul(groundRadius(up, PlayerR))
	p.vel = V3{}
	p.airT = 0
	p.grounded = true
	p.lastKick = 0
	p.Stun = 0
	p.Charge = 0
	p.dir = 1
}

func (w *World) SetInput(id int, in Input) {
	if p, ok := w.Players[id]; ok {
		p.in = in
	}
}

// --- simulation ----------------------------------------------------------

func (w *World) Step(dt float64) {
	w.T += dt
	w.Tick++
	for _, id := range w.order {
		w.stepPlayer(w.Players[id], dt)
	}
	for _, pr := range w.Props {
		w.stepProp(pr, dt)
	}
	w.resolveHits()
}

func (w *World) stepPlayer(p *Player, dt float64) {
	in := p.in
	p.in.Jump = false
	if p.Stun > 0 {
		p.Stun -= dt
	}

	up := p.up()
	mv := in.Move.Rej(up)
	if mv.Len() > 1 {
		mv = mv.Norm()
	}

	if p.Stun <= 0 && mv.Len() > 0.1 {
		p.yaw = yawOf(mv, up)
	}

	if p.grounded && p.Stun <= 0 {
		vt := p.vel.Rej(up)
		speed := RunSpeed
		if inWater(up) {
			speed *= WaterSpeed
		}
		p.vel = vt.Add(mv.Mul(speed).Sub(vt).Mul(1 - math.Exp(-dt*14)))
		if in.Jump {
			p.vel = p.vel.Add(up.Mul(JumpSpeed))
			p.grounded = false
		}
	}

	// Kick: hold to charge, release to swing. The bar ping-pongs so releasing
	// at the wrong moment costs you.
	if in.Kick && p.Stun <= 0 {
		if !p.kick {
			p.Charge = 0
			p.dir = 1
		}
		p.kick = true
		p.Charge += p.dir * dt / ChargeTime
		if p.Charge >= 1 {
			p.Charge, p.dir = 1, -1
		}
		if p.Charge <= 0 {
			p.Charge, p.dir = 0, 1
		}
	} else if p.kick {
		p.kick = false
		w.doKick(p)
		p.Charge = 0
	}

	landed := w.integrate(&p.body, dt)

	// Solid props are obstacles. A contact cancels the tick's movement instead
	// of redirecting it: letting the tangential part through made a graze whip
	// the player - and the camera bolted to them - around the prop at running
	// speed, which read as the screen shaking. You stop, then steer around.
	if p.grounded {
		from := p.pos
		up := p.up()
		for _, pr := range w.Props {
			if !pr.grounded || !pr.solid {
				continue
			}
			off := p.pos.Sub(pr.pos)
			// Only props at your own height are obstacles. Measuring the
			// tangential gap alone made a prop on the far side of the planet
			// (or straight below you) look like a collision: it has almost no
			// tangential offset, so it froze the player in place.
			if math.Abs(off.Dot(up)) > TouchHeight {
				continue
			}
			min := p.hitR + pr.hitR + 0.02
			if off.Rej(up).Len() >= min {
				continue
			}
			p.pos = from
			d := from.Sub(pr.pos).Rej(up)
			if l := d.Len(); l < min {
				n := d.Mul(1 / math.Max(l, 1e-4))
				if l < 1e-4 {
					n = facing(p.yaw+math.Pi, up)
				}
				// never teleport out of a deep overlap (a prop respawning on
				// top of you); walk out over a few ticks instead
				p.pos = from.Add(n.Mul(math.Min(min-l, 0.25)))
			}
			p.vel = V3{}
		}
		up = p.up()
		p.pos = up.Mul(groundRadius(up, p.radius))
	}

	if landed {
		p.Stun = StunTime
		w.onLand(&p.body)
	}
}

// AnimalWalk is how fast the critters amble around.
const AnimalWalk = 1.7

// walkAnimal alternates between wandering in a straight line and stopping to
// graze. It never leaves the ground, so the client can swing its legs.
func (w *World) walkAnimal(pr *Prop, up V3, dt float64) {
	pr.walkT -= dt
	if pr.walkT <= 0 {
		pr.walkT = 2.5 + w.rng.Float64()*5
		pr.walking = !pr.walking
		if pr.walking {
			east, north := frame(up)
			for attempt := 0; attempt < 8; attempt++ {
				a := w.rng.Float64() * 2 * math.Pi
				dir := north.Mul(math.Cos(a)).Add(east.Mul(math.Sin(a)))
				// do not stroll into a lake
				ahead := up.Mul(math.Cos(3 / PlanetR)).Add(dir.Mul(math.Sin(3 / PlanetR))).Norm()
				if !inWater(ahead) {
					pr.heading = dir
					break
				}
			}
		}
	}
	if !pr.walking {
		pr.vel = V3{}
		return
	}
	// A walk is up to 13m, so the heading chosen above is not enough: stop at
	// the shoreline when the next step would be water. An animal that is
	// already wet keeps going, or one kicked into a lake could never leave.
	if !inWater(up) && inWater(up.Mul(math.Cos(1/PlanetR)).Add(pr.heading.Mul(math.Sin(1/PlanetR))).Norm()) {
		pr.walking = false
		pr.walkT = 1 + w.rng.Float64()*2
		pr.vel = V3{}
		return
	}
	pr.yaw = yawOf(pr.heading, up)
	pr.vel = pr.heading.Mul(AnimalWalk)
}

func (w *World) stepProp(pr *Prop, dt float64) {
	up := pr.up()
	if pr.grounded && pr.animal && pr.lastKick == 0 {
		w.walkAnimal(pr, up, dt)
	}
	if pr.grounded && !pr.animal {
		pr.vel = pr.vel.Mul(math.Max(0, 1-4*dt))
		if pr.vel.Len() < 0.02 {
			pr.vel = V3{}
		}
	}
	if w.integrate(&pr.body, dt) {
		pr.settleT = 0
		w.onLand(&pr.body)
	}
	if pr.grounded {
		pr.settleT += dt
		// animals roam where they like; only kicked-about props go home again
		if !pr.animal && pr.settleT > RespawnT {
			pr.pos = pr.Spawn
			pr.vel = V3{}
			pr.settleT = 0
			pr.dirty = true
		}
	}
	if !pr.grounded || pr.vel.Len() > 0.02 || pr.lastKick != 0 || pr.settleT == 0 {
		pr.dirty = true
	}
}

// resolveHits lets anything that is flying knock into anything else. Only
// moving bodies are tested, so a quiet planet costs nothing per tick.
func (w *World) resolveHits() {
	var flyers []*body
	for _, pr := range w.Props {
		if !pr.grounded {
			flyers = append(flyers, &pr.body)
		}
	}
	for _, id := range w.order {
		if p := w.Players[id]; !p.grounded {
			flyers = append(flyers, &p.body)
		}
	}
	for _, a := range flyers {
		if a.hitTick != 0 && w.Tick-a.hitTick < 6 {
			continue
		}
		speed := a.vel.Len()
		if speed < 6 {
			continue
		}
		for _, pr := range w.Props {
			if b := &pr.body; b != a {
				w.hit(a, b, speed)
			}
		}
		for _, id := range w.order {
			if b := &w.Players[id].body; b != a {
				w.hit(a, b, speed)
			}
		}
	}
}

// hit flings b away from a flying body a and pays the kicker a chain bonus.
// b keeps no claim on a's kick, so points come from the bonus, not from a
// second hang-time payout.
func (w *World) hit(a, b *body, speed float64) {
	d := b.pos.Sub(a.pos)
	l := d.Len()
	if l > a.hitR+b.hitR || l < 1e-6 {
		return
	}
	if b.hitTick != 0 && w.Tick-b.hitTick < 6 {
		return
	}
	n := d.Mul(1 / l)
	dir := n.Mul(0.85).Add(a.up().Mul(0.35)).Norm()
	b.vel = dir.Mul(speed * 0.75).ClampLen(escapeAt(b.pos.Len()) * 0.8)
	b.grounded = false
	b.airT = 0
	b.hitTick = w.Tick
	b.lastKick = 0
	a.hitTick = w.Tick
	a.vel = a.vel.Mul(0.55)

	if a.lastKick == 0 {
		return
	}
	k := w.Players[a.lastKick]
	if k == nil {
		return
	}
	pts := int(math.Round(ChainBase + speed*1.5))
	k.Score += pts
	w.Events = append(w.Events, Event{K: "chain", P: b.pos.Arr(), V: float64(pts), ID: k.ID})
}

// integrate advances one body. It reports the tick the body touched the ground,
// which is where flight time turns into points.
func (w *World) integrate(b *body, dt float64) (landed bool) {
	if b.grounded {
		// Walk along the tangent, then snap back onto the terrain under us.
		b.pos = b.pos.Add(b.vel.Mul(dt))
		up := b.pos.Norm()
		b.pos = up.Mul(groundRadius(up, b.radius))
		b.vel = b.vel.Rej(up)
		return false
	}

	r := math.Max(b.pos.Len(), 1)
	up := b.pos.Mul(1 / r)
	b.vel = b.vel.Sub(up.Mul(gravConst / (r * r) * dt))
	b.pos = b.pos.Add(b.vel.Mul(dt))
	b.airT += dt

	up = b.pos.Norm()
	if r = b.pos.Len(); r <= groundRadius(up, b.radius) {
		b.pos = up.Mul(groundRadius(up, b.radius))
		vr := b.vel.Dot(up)
		if vr < 0 {
			if b.rest > 0 && -vr > 4 {
				// bouncy props give one hop before settling; onLand still
				// awards the kicker on this first touch.
				b.vel = b.vel.Sub(up.Mul(vr * (1 + b.rest)))
				return true
			}
			b.vel = b.vel.Sub(up.Mul(vr))
		}
		b.grounded = true
		return true
	}
	return false
}

func timingMult(charge float64) float64 {
	if charge >= SweetLo {
		return 1.5
	}
	return 0.45 + 0.55*(charge/SweetLo)
}

func (w *World) doKick(p *Player) {
	up := p.up()
	fwd := facing(p.yaw, up)
	c := p.Charge
	run := clamp(p.vel.Rej(up).Len()/RunSpeed, 0, 1)
	mult := timingMult(c)
	power := MaxKick * c * (0.3 + 0.7*run) * mult

	t, tid, tPlayer := w.findTarget(p, fwd, up)
	if t == nil {
		w.Events = append(w.Events, Event{K: "whiff", P: p.pos.Add(fwd.Mul(3)).Arr()})
		return
	}

	// Every kick lifts as well as pushes, so the arc always comes back down.
	dir := fwd.Mul(0.8).Add(up.Mul(0.9)).Norm()
	r := math.Max(t.pos.Len(), 1)
	t.vel = t.vel.Add(dir.Mul(power)).ClampLen(escapeAt(r) * 0.8)
	t.grounded = false
	t.airT = 0
	t.lastKick = p.ID
	if tPlayer {
		p.Kicks++
		w.Players[tid].Kicked++
	}

	kind := "kick"
	if mult >= 1.5 {
		kind = "perfect"
	}
	w.Events = append(w.Events, Event{K: kind, P: t.pos.Arr(), V: math.Round(power), ID: p.ID, O: tid, Pl: tPlayer})
}

func (w *World) findTarget(p *Player, fwd, up V3) (*body, int, bool) {
	var best *body
	bestID, bestPl := 0, false
	bestD := math.Inf(1)
	try := func(b *body, id int, isPlayer bool) {
		d := b.pos.Sub(p.pos)
		l := d.Len()
		if l < 1e-6 {
			return
		}
		// Props are hit on their edge, players at their centre: reaching a
		// rock, a ball or a sheep is easier because the body has some size,
		// while player-to-player reach is the plain distance it always was.
		edge := 0.0
		if !isPlayer {
			edge = b.hitR
		}
		if l-edge > KickRange || l > bestD {
			return
		}
		// point blank: you ran into it, so being turned away should not matter
		if l > KickTouch && d.Mul(1/l).Dot(fwd) < KickCone {
			return
		}
		best, bestD, bestID, bestPl = b, l, id, isPlayer
	}
	for _, id := range w.order {
		if id == p.ID {
			continue
		}
		q := w.Players[id]
		if q.grounded && q.Stun > 0 {
			continue // freshly landed players get a moment
		}
		try(&q.body, id, true)
	}
	for _, pr := range w.Props {
		try(&pr.body, pr.Idx, false)
	}
	return best, bestID, bestPl
}

func (w *World) onLand(b *body) {
	at := b.airT
	b.airT = 0
	if at > 0.15 && inWater(b.pos.Norm()) {
		w.Events = append(w.Events, Event{K: "splash", P: b.pos.Arr()})
	}
	if b.lastKick == 0 || at < 0.5 {
		b.lastKick = 0
		return
	}
	if k := w.Players[b.lastKick]; k != nil {
		pts := int(math.Round(10 + at*35))
		k.Score += pts
		w.Events = append(w.Events, Event{K: "score", P: b.pos.Arr(), V: float64(pts), ID: k.ID})
	}
	b.lastKick = 0
}

// --- wire format ---------------------------------------------------------

type PState struct {
	I  int        `json:"i"`
	N  string     `json:"n"`
	P  [3]float64 `json:"p"`
	Y  float64    `json:"y"`
	S  int        `json:"s"` // 0 grounded, 1 airborne, 2 stunned
	A  float64    `json:"a"` // air time
	C  float64    `json:"c"` // charge 0..1
	Sc int        `json:"sc"`
	Ks int        `json:"ks,omitempty"` // kicks landed on other players
	Kd int        `json:"kd,omitempty"` // kicks taken from other players
	Tg int        `json:"tg,omitempty"` // what a kick would hit right now
	Tp bool       `json:"tp,omitempty"` // Tg refers to a player
}

type BState struct {
	I int        `json:"i"`
	P [3]float64 `json:"p"`
	Y float64    `json:"y"` // facing, so walking animals turn
	A float64    `json:"a"`
	G bool       `json:"g"`
}

type Snapshot struct {
	T string   `json:"t"` // "s"
	K uint64   `json:"k"`
	P []PState `json:"p"`
	O []BState `json:"o,omitempty"`
	E []Event  `json:"e,omitempty"`
}

func (w *World) Snapshot() Snapshot {
	s := Snapshot{T: "s", K: w.Tick, P: make([]PState, 0, len(w.order)), E: w.Events}
	for _, id := range w.order {
		p := w.Players[id]
		st := 0
		if !p.grounded {
			st = 1
		}
		if p.Stun > 0 {
			st = 2
		}
		_, tid, tPl := w.findTarget(p, facing(p.yaw, p.up()), p.up())
		s.P = append(s.P, PState{
			I: id, N: p.Name, P: p.pos.Arr(), Y: r3(p.yaw), S: st,
			A: r3(p.airT), C: r3(p.Charge), Sc: p.Score, Ks: p.Kicks, Kd: p.Kicked, Tg: tid, Tp: tPl,
		})
	}
	for _, pr := range w.Props {
		if !pr.dirty {
			continue
		}
		s.O = append(s.O, BState{I: pr.Idx, P: pr.pos.Arr(), Y: r3(pr.yaw), A: r3(pr.airT), G: pr.grounded})
		pr.dirty = false
	}
	w.Events = nil
	return s
}

type PropDef struct {
	I int        `json:"i"`
	K string     `json:"k"`
	P [3]float64 `json:"p"`
	Y float64    `json:"y"`
	S float64    `json:"s"`
}

type Welcome struct {
	T     string    `json:"t"` // "w"
	You   int       `json:"you"`
	R     float64   `json:"r"`
	PropR float64   `json:"pr"` // physics centre height of a resting prop
	Water float64   `json:"water"`
	Tick  float64   `json:"tick"` // snapshots per second, drives client interpolation
	Props []PropDef `json:"props"`
	Kick  float64   `json:"kick"`
	Sweet float64   `json:"sweet"`
}

func (w *World) Welcome(id int) Welcome {
	m := Welcome{T: "w", You: id, R: PlanetR, PropR: PropR, Water: WaterLevel, Kick: MaxKick, Sweet: SweetLo}
	for _, pr := range w.Props {
		m.Props = append(m.Props, PropDef{
			I: pr.Idx, K: pr.Kind, P: pr.pos.Arr(), Y: r3(pr.yaw), S: r3(pr.Scale),
		})
	}
	return m
}
