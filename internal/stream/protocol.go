package stream

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/TylerPetri/p2p-networking-project/engine"
)

const (
	version = 1
	app     = "p2p-streaming"
	topic   = "streaming-v1"
	prefix  = "p2pstream://v1/"
	lease   = 15 * time.Second
)

type invite struct {
	Version int    `json:"v"`
	Kind    string `json:"kind"`
	Network string `json:"network"`
	Boot    string `json:"bootstrap"`
	Creator string `json:"creator,omitempty"`
	Stream  string `json:"stream,omitempty"`
}

func (i invite) link() string {
	data, _ := json.Marshal(i)
	return prefix + base64.RawURLEncoding.EncodeToString(data)
}

func decode(data []byte, dst any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("unexpected trailing JSON")
	}
	return nil
}

func parseInvite(link string) (invite, engine.Invitation, error) {
	var i invite
	var boot engine.Invitation
	raw, ok := strings.CutPrefix(strings.TrimSpace(link), prefix)
	if !ok || len(raw) > 8192 {
		return i, boot, errors.New("invalid v1 streaming link")
	}
	data, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil || decode(data, &i) != nil || i.Version != version {
		return i, boot, errors.New("invalid v1 invite")
	}
	boot, err = engine.ParseInvitation(i.Boot)
	if err != nil {
		return i, boot, err
	}
	if i.Network != boot.NetworkID {
		return i, boot, errors.New("bootstrap network mismatch")
	}
	switch {
	case i.Kind == "network" && i.Creator == "" && i.Stream == "":
	case i.Kind == "stream" && hexID(i.Creator, 32) && hexID(i.Stream, 16):
	default:
		return i, boot, errors.New("invalid invite target")
	}
	return i, boot, nil
}

func hexID(id string, size int) bool {
	b, err := hex.DecodeString(id)
	return err == nil && len(b) == size && hex.EncodeToString(b) == id
}

// The SDK signs the topic and entire encoded record, including its network,
// logical recipient, kind, timestamp, and SDP. Identity comes from the SDK envelope.
type record struct {
	Version int    `json:"v"`
	Network string `json:"network"`
	Kind    string `json:"kind"`
	At      int64  `json:"at"`
	Name    string `json:"name,omitempty"`
	Stream  string `json:"stream,omitempty"`
	To      string `json:"to,omitempty"`
	Call    string `json:"call,omitempty"`
	SDP     string `json:"sdp,omitempty"`
}

func (r record) valid(network string, now time.Time) bool {
	at := time.UnixMilli(r.At)
	if r.Version != version || r.Network != network || !at.Add(lease).After(now) || at.After(now.Add(3*time.Second)) {
		return false
	}
	switch r.Kind {
	case "presence":
		return len(r.Name) > 0 && len(r.Name) <= 80 && r.Stream == "" && r.To == "" && r.Call == "" && r.SDP == ""
	case "live":
		return (r.Stream == "" || hexID(r.Stream, 16)) && r.Name == "" && r.To == "" && r.Call == "" && r.SDP == ""
	case "watching":
		return r.Name == "" && r.Call == "" && r.SDP == "" &&
			((r.Stream == "" && r.To == "") || (hexID(r.Stream, 16) && hexID(r.To, 32)))
	case "offer", "answer", "bye":
		return r.Name == "" && hexID(r.Stream, 16) && hexID(r.To, 32) && hexID(r.Call, 16) &&
			((r.Kind == "bye" && r.SDP == "") || (r.Kind != "bye" && len(r.SDP) > 0 && len(r.SDP) <= 24*1024))
	}
	return false
}
