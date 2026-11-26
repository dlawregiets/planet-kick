// Planet Kick: authoritative Go server. It owns the simulation, ticks it at
// 30Hz and streams snapshots to every connected browser over one websocket.
package main

import (
	"context"
	crand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"log"
	"math/rand/v2"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"planetkick/internal/game"
	"planetkick/internal/store"
)

type client struct {
	id  int
	ws  *websocket.Conn
	out chan []byte

	acct store.Player // durable identity, carries the saved score

	mu   sync.Mutex
	in   game.Input
	jump bool
}

func (c *client) readLoop() {
	defer c.ws.Close()
	for {
		_, buf, err := c.ws.ReadMessage()
		if err != nil {
			return
		}
		var m struct {
			T string     `json:"t"`
			M [3]float64 `json:"m"`
			J bool       `json:"j"`
			K bool       `json:"k"`
		}
		if json.Unmarshal(buf, &m) != nil || m.T != "i" {
			continue
		}
		c.mu.Lock()
		c.in = game.Input{
			Move: game.V3{X: m.M[0], Y: m.M[1], Z: m.M[2]},
			Kick: m.K,
		}
		if m.J {
			c.jump = true
		}
		c.mu.Unlock()
	}
}

func (c *client) writeLoop() {
	for b := range c.out {
		// a phone that slept or lost wifi must not hold its slot forever:
		// without a deadline the write blocks and the server fills with ghosts
		c.ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if err := c.ws.WriteMessage(websocket.TextMessage, b); err != nil {
			return
		}
	}
}

func (c *client) send(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	c.trySend(b)
}

// trySend never blocks: a slow client just misses a snapshot and interpolates.
func (c *client) trySend(b []byte) {
	select {
	case c.out <- b:
	default:
	}
}

type statsUpdate struct {
	id     int64
	score  int
	kicks  int
	kicked int
}

type hub struct {
	mu    sync.Mutex
	w     *game.World
	cs    map[int]*client
	db    *store.SQLite
	saves chan statsUpdate
}

func (h *hub) run() {
	dt := 1.0 / game.TickRate
	for range time.Tick(time.Second / game.TickRate) {
		h.mu.Lock()
		for id, c := range h.cs {
			c.mu.Lock()
			in := c.in
			in.Jump = c.jump
			c.jump = false
			c.mu.Unlock()
			h.w.SetInput(id, in)
		}
		h.w.Step(dt)
		// persist only when a number actually changed; the writer goroutine
		// keeps a slow disk out of the tick. The send never blocks: if the
		// writer is behind, acct is left stale and the next tick resends.
		for id, c := range h.cs {
			if p, ok := h.w.Players[id]; ok && (p.Score != c.acct.Score || p.Kicks != c.acct.Kicks || p.Kicked != c.acct.Kicked) {
				select {
				case h.saves <- statsUpdate{id: c.acct.ID, score: p.Score, kicks: p.Kicks, kicked: p.Kicked}:
					c.acct.Score, c.acct.Kicks, c.acct.Kicked = p.Score, p.Kicks, p.Kicked
				default:
				}
			}
		}
		snap, err := json.Marshal(h.w.Snapshot())
		if err == nil {
			for _, c := range h.cs {
				c.trySend(snap)
			}
		}
		h.mu.Unlock()
	}
}

// revalidate marks the static files as no-cache: the browser keeps them but
// asks first, so a phone that cannot force a reload still picks up a new build
// and an unchanged file costs a 304, not a download.
func revalidate(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		h.ServeHTTP(w, r)
	})
}

var upgrader = websocket.Upgrader{
	CheckOrigin: func(*http.Request) bool {
		return true // no cookies, no sessions, nothing to protect
	},
}

func (h *hub) handleWS(w http.ResponseWriter, r *http.Request) {
	// The browser keeps this token in localStorage, so a refresh (or a server
	// restart) finds the same name and score again.
	acct, err := h.player(r.URL.Query().Get("p"))
	if err != nil {
		log.Printf("load player: %v", err)
		http.Error(w, "player store unavailable", http.StatusInternalServerError)
		return
	}

	ws, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	ws.SetReadLimit(1024)

	h.mu.Lock()
	p, err := h.w.AddPlayer(acct.Name)
	if err != nil {
		online := len(h.cs)
		h.mu.Unlock()
		// say why, or the browser just retries silently forever
		ws.WriteMessage(websocket.TextMessage, []byte(`{"t":"full"}`))
		ws.Close()
		log.Printf("refused %q: %v (%d online)", acct.Name, err, online)
		return
	}
	p.Score = acct.Score
	p.Kicks, p.Kicked = acct.Kicks, acct.Kicked
	c := &client{id: p.ID, ws: ws, out: make(chan []byte, 32), acct: acct}
	h.cs[p.ID] = c
	welcome := h.w.Welcome(p.ID)
	online := len(h.cs)
	h.mu.Unlock()

	log.Printf("join %d %q score=%d (%d online)", p.ID, p.Name, p.Score, online)
	go c.writeLoop()
	c.send(welcome)
	c.readLoop()

	h.mu.Lock()
	delete(h.cs, p.ID)
	h.w.RemovePlayer(p.ID)
	online = len(h.cs)
	h.mu.Unlock()
	log.Printf("left %d (%d online)", p.ID, online)
}

// player resolves a browser token to its durable player record, creating one
// with a random name the first time we see it.
func (h *hub) player(token string) (store.Player, error) {
	ctx := context.Background()
	token = normalizeToken(token)
	p, ok, err := h.db.Load(ctx, token)
	if err != nil || ok {
		return p, err
	}
	return h.db.Create(ctx, token, randomName())
}

// normalizeToken accepts the browser's hex token and replaces anything else.
func normalizeToken(t string) string {
	if len(t) >= 16 && len(t) <= 64 {
		if _, err := hex.DecodeString(t); err == nil {
			return t
		}
	}
	b := make([]byte, 16)
	if _, err := crand.Read(b); err != nil {
		return hex.EncodeToString([]byte(time.Now().String()))
	}
	return hex.EncodeToString(b)
}

var nameAdjectives = []string{
	"Brave", "Sneaky", "Wobbly", "Sunny", "Grumpy", "Zippy", "Cosmic", "Muddy",
	"Bouncy", "Slippery", "Turbo", "Sleepy", "Fuzzy", "Rocket", "Dizzy", "Chunky",
}

var nameAnimals = []string{
	"Otter", "Badger", "Moose", "Gecko", "Panda", "Frog", "Walrus", "Llama",
	"Beetle", "Hedgehog", "Yak", "Ferret", "Toucan", "Capybara", "Squid", "Marmot",
}

func randomName() string {
	return nameAdjectives[rand.IntN(len(nameAdjectives))] + " " +
		nameAnimals[rand.IntN(len(nameAnimals))]
}

// saveStats drains score and kick updates off the tick thread.
func saveStats(db *store.SQLite, ch <-chan statsUpdate) {
	ctx := context.Background()
	for u := range ch {
		if err := db.SaveStats(ctx, u.id, u.score, u.kicks, u.kicked); err != nil {
			log.Printf("save stats for %d: %v", u.id, err)
		}
	}
}

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	web := flag.String("web", "web", "directory served to browsers")
	db := flag.String("db", "planetkick.db", "sqlite database file (empty for :memory:)")
	seed := flag.Int64("seed", 1, "world seed")
	flag.Parse()

	st, err := store.OpenSQLite(*db)
	if err != nil {
		log.Fatalf("open %s: %v", *db, err)
	}
	defer st.Close()

	h := &hub{w: game.NewWorld(*seed), cs: map[int]*client{}, db: st, saves: make(chan statsUpdate, 256)}
	go saveStats(st, h.saves)
	go h.run()

	mux := http.NewServeMux()
	mux.HandleFunc("/ws", h.handleWS)
	mux.Handle("/", revalidate(http.FileServer(http.Dir(*web))))

	log.Printf("planet kick on %s (web: %s, db: %s)", *addr, *web, *db)
	log.Fatal(http.ListenAndServe(*addr, mux))
}
