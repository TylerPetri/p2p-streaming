package stream

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/TylerPetri/p2p-networking-project/engine"
)

type node struct {
	e       *engine.Engine
	ctx     context.Context
	cancel  context.CancelFunc
	id      string
	network invite

	mu             sync.Mutex
	name           string
	live           string
	watching       record
	people         map[string]record
	streams        map[string]record
	watchers       map[string]record
	inbox          []signal
	target         invite
	bootstrapOK    bool
	bootstrapTried bool
	uiSeen         time.Time
	lastAt         int64
}

type signal struct {
	From string `json:"from"`
	record
}

type person struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type broadcast struct {
	person
	Stream  string `json:"stream"`
	Viewers int    `json:"viewers"`
}

type snapshot struct {
	ID             string      `json:"id"`
	NetworkLink    string      `json:"networkLink"`
	StreamLink     string      `json:"streamLink,omitempty"`
	Target         invite      `json:"target"`
	People         []person    `json:"people"`
	Live           []broadcast `json:"live"`
	Signals        []signal    `json:"signals,omitempty"`
	Connected      bool        `json:"connected"`
	BootstrapTried bool        `json:"bootstrapTried"`
	BootstrapOK    bool        `json:"bootstrapOK"`
	Streaming      bool        `json:"streaming"`
}

func newNode(identity *engine.Identity, network, bind, name string) (*node, error) {
	e, err := engine.New(engine.Config{Identity: identity, NetworkID: network, Application: app, Bind: bind,
		Name: name, MessageTimeout: 40 * time.Second})
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := e.Start(ctx); err != nil {
		cancel()
		e.Close()
		return nil, err
	}
	n := &node{e: e, ctx: ctx, cancel: cancel, id: identity.SigningID(), name: name,
		people: make(map[string]record), streams: make(map[string]record), watchers: make(map[string]record)}
	return n, nil
}

func (n *node) run(boot engine.Invitation, cidrs []string) {
	if len(boot.Bootstraps) > 0 {
		go n.rejoin(boot, cidrs)
	}
	go n.loop()
}

func (n *node) close() { n.cancel(); n.e.Close() }

func (n *node) rejoin(boot engine.Invitation, cidrs []string) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		if len(n.e.Peers()) == 0 {
			ctx, cancel := context.WithTimeout(n.ctx, 4*time.Second)
			result, _ := n.e.Join(ctx, boot, engine.JoinOptions{AllowedCIDRs: cidrs})
			cancel()
			n.mu.Lock()
			n.bootstrapTried = true
			n.bootstrapOK = n.bootstrapOK || len(result.Connected) > 0
			n.mu.Unlock()
		}
		select {
		case <-n.ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (n *node) loop() {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-n.ctx.Done():
			return
		case <-ticker.C:
			n.mu.Lock()
			if time.Since(n.uiSeen) > 10*time.Second {
				n.live = ""
				n.watching = record{Kind: "watching"}
			}
			n.announce()
			n.prune(time.Now())
			n.mu.Unlock()
		case m, ok := <-n.e.Messages():
			if !ok {
				return
			}
			n.receive(m)
		case event, ok := <-n.e.Events():
			if !ok {
				return
			}
			if event.Type == engine.EventPeerConnected {
				n.mu.Lock()
				n.announce()
				n.mu.Unlock()
			}
		}
	}
}

func (n *node) publish(r record) error {
	now := time.Now()
	r.Version, r.Network, r.At = version, n.network.Network, max(now.UnixMilli(), n.lastAt+1)
	n.lastAt = r.At
	if !r.valid(n.network.Network, time.Now()) {
		return fmt.Errorf("invalid %s record", r.Kind)
	}
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return n.e.Publish(n.ctx, topic, data)
}

// Caller holds n.mu so a stale heartbeat cannot follow a local stop.
func (n *node) announce() {
	_ = n.publish(record{Kind: "presence", Name: n.name})
	_ = n.publish(record{Kind: "live", Stream: n.live})
	_ = n.publish(n.watching)
}

func (n *node) prune(now time.Time) {
	for _, records := range []map[string]record{n.people, n.streams, n.watchers} {
		for id, r := range records {
			if !r.valid(n.network.Network, now) {
				delete(records, id)
			}
		}
	}
}

func (n *node) receive(m engine.Message) {
	if m.Topic != topic {
		return
	}
	from := hex.EncodeToString(m.SigningKey)
	if !hexID(from, 32) || from == n.id {
		return
	}
	var r record
	if decode(m.Data, &r) != nil || !r.valid(n.network.Network, time.Now()) {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	var records map[string]record
	switch r.Kind {
	case "presence":
		records = n.people
	case "live":
		records = n.streams
	case "watching":
		records = n.watchers
	default:
		if r.To != n.id || len(n.inbox) >= 64 {
			return
		}
		n.inbox = append(n.inbox, signal{From: from, record: r})
		return
	}
	if current, ok := records[from]; ok && current.At >= r.At {
		return
	}
	if _, ok := records[from]; !ok && len(records) >= 256 {
		return
	}
	records[from] = r
}

func (n *node) status() snapshot {
	n.mu.Lock()
	defer n.mu.Unlock()
	now := time.Now()
	n.uiSeen = now
	n.prune(now)
	s := snapshot{ID: n.id, NetworkLink: n.network.link(), Target: n.target, People: []person{}, Live: []broadcast{},
		Connected: len(n.e.Peers()) > 0, BootstrapTried: n.bootstrapTried, BootstrapOK: n.bootstrapOK, Streaming: n.live != ""}
	self := person{ID: n.id, Name: n.name}
	s.People = append(s.People, self)
	for id, r := range n.people {
		s.People = append(s.People, person{ID: id, Name: r.Name})
	}
	if n.live != "" {
		i := n.network
		i.Kind, i.Creator, i.Stream = "stream", n.id, n.live
		s.StreamLink = i.link()
		s.Live = append(s.Live, n.broadcast(self, n.live))
	}
	for id, r := range n.streams {
		if r.Stream == "" {
			continue
		}
		name := n.people[id].Name
		if name == "" {
			name = "Creator"
		}
		s.Live = append(s.Live, n.broadcast(person{ID: id, Name: name}, r.Stream))
	}
	for _, signal := range n.inbox {
		if signal.valid(n.network.Network, now) {
			s.Signals = append(s.Signals, signal)
		}
	}
	n.inbox = nil
	return s
}

func (n *node) broadcast(p person, stream string) broadcast {
	b := broadcast{person: p, Stream: stream}
	for id, r := range n.watchers {
		if id != p.ID && r.To == p.ID && r.Stream == stream {
			b.Viewers++
		}
	}
	if n.id != p.ID && n.watching.To == p.ID && n.watching.Stream == stream {
		b.Viewers++
	}
	return b
}

func newStreamID() string {
	var b [16]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
