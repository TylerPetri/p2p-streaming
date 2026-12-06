package stream

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/TylerPetri/p2p-networking-project/engine"
)

func TestInviteTargetsAndNetworkScope(t *testing.T) {
	network := strings.Repeat("a", 64)
	id := strings.Repeat("b", 64)
	boot, err := (engine.Invitation{
		Version:    engine.InvitationVersion,
		NetworkID:  network,
		Bootstraps: []engine.BootstrapPeer{{Address: "192.168.1.2:9230", PeerID: id, SigningID: id}},
	}).Encode()
	if err != nil {
		t.Fatal(err)
	}
	base := invite{Version: version, Kind: "network", Network: network, Boot: boot}
	stream := base
	stream.Kind, stream.Creator, stream.Stream = "stream", id, strings.Repeat("c", 32)
	for _, good := range []invite{base, stream} {
		if got, _, err := parseInvite(good.link()); err != nil || got != good {
			t.Fatalf("invite round trip = %+v, %v", got, err)
		}
	}
	badTarget, badNetwork, badVersion := stream, base, base
	badTarget.Creator = ""
	badNetwork.Network = id
	badVersion.Version++
	for _, bad := range []invite{badTarget, badNetwork, badVersion} {
		if _, _, err := parseInvite(bad.link()); err == nil {
			t.Fatal("accepted invalid invite")
		}
	}
}

func TestFreshIdentityDeduplicationAndLeave(t *testing.T) {
	netID := strings.Repeat("a", 64)
	self := strings.Repeat("b", 64)
	stream := strings.Repeat("c", 32)
	at := time.Now()
	n := &node{id: self, network: invite{Network: netID},
		people: map[string]record{}, streams: map[string]record{}, watchers: map[string]record{}}
	peer := make([]byte, 32)
	send := func(r record) {
		t.Helper()
		data, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		n.receive(engine.Message{Topic: topic, SigningKey: peer, Data: data})
	}
	r := record{Version: version, Network: netID, Kind: "watching", At: at.UnixMilli(), To: self, Stream: stream}
	send(r)
	send(r)
	if got := n.broadcast(person{ID: self}, stream).Viewers; got != 1 {
		t.Fatalf("viewers = %d", got)
	}
	leave := r
	leave.At++
	leave.To, leave.Stream = "", ""
	send(leave)
	send(r)
	if got := n.broadcast(person{ID: self}, stream).Viewers; got != 0 {
		t.Fatalf("viewers after leave = %d", got)
	}
	r.At += 2
	send(r)
	n.prune(at.Add(lease + time.Second))
	if len(n.watchers) != 0 {
		t.Fatal("expired watcher retained")
	}
	r.Network = self
	send(r)
	if len(n.watchers) != 0 {
		t.Fatal("cross-network record accepted")
	}
}
