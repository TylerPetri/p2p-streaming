package stream

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/TylerPetri/p2p-networking-project/engine"
	qrcode "github.com/skip2/go-qrcode"
)

//go:embed web/*
var assets embed.FS

type Options struct {
	StateDir     string
	Role         string
	HTTP         string
	Bind         string
	STUN         string
	AllowedCIDRs []string
}

type Server struct {
	options  Options
	identity *engine.Identity
	http     *http.Server
	host     string
	mu       sync.Mutex
	node     *node
}

func identity(dir string) (*engine.Identity, error) {
	if dir == "" {
		return nil, errors.New("state directory is required")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	return engine.LoadOrCreateIdentity(filepath.Join(dir, "identity.json"))
}

func Start(o Options) (*Server, error) {
	if o.Role != "creator" && o.Role != "viewer" {
		return nil, errors.New("invalid role")
	}
	if o.Bind == "" {
		o.Bind = "0.0.0.0:0"
	}
	if o.HTTP == "" {
		o.HTTP = "127.0.0.1:0"
	}
	host, _, err := net.SplitHostPort(o.HTTP)
	if err != nil || host != "127.0.0.1" {
		return nil, errors.New("UI must bind to IPv4 loopback")
	}
	id, err := identity(o.StateDir)
	if err != nil {
		return nil, err
	}
	l, err := net.Listen("tcp4", o.HTTP)
	if err != nil {
		return nil, err
	}
	s := &Server{options: o, identity: id, host: l.Addr().String()}
	s.http = &http.Server{Handler: s.routes(), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 8 * time.Second, WriteTimeout: 8 * time.Second, MaxHeaderBytes: 16 * 1024}
	go s.http.Serve(l)
	return s, nil
}

func (s *Server) URL() string { return "http://" + s.host + "/" }

func (s *Server) Close() {
	_ = s.http.Close()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.node != nil {
		s.node.close()
		s.node = nil
	}
}

func (s *Server) Join(link, name string) error {
	i, boot, err := parseInvite(link)
	if err != nil {
		return err
	}
	if err := validName(name); err != nil {
		return err
	}
	if s.options.Role == "creator" && i.Kind == "stream" {
		return errors.New("use a network invite to create a broadcast")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if n := s.node; n != nil && n.network.Network == i.Network && n.network.Boot == i.Boot {
		n.mu.Lock()
		n.target, n.name = i, name
		n.mu.Unlock()
		return nil
	}
	if s.node != nil {
		s.node.close()
		s.node = nil
	}
	n, err := newNode(s.identity, i.Network, s.options.Bind, name)
	if err != nil {
		return err
	}
	n.target = i
	n.network = invite{Version: version, Kind: "network", Network: i.Network, Boot: i.Boot}
	n.watching = record{Kind: "watching"}
	s.node = n
	n.run(boot, s.options.AllowedCIDRs)
	return nil
}

func validName(name string) error {
	if strings.TrimSpace(name) == "" || len(name) > 80 {
		return errors.New("enter a display name of 1–80 bytes")
	}
	return nil
}

// Seed only bootstraps the overlay and relays SDK gossip. It never receives media.
func Seed(ctx context.Context, dir, bind, advertised, network string) (string, error) {
	id, err := identity(dir)
	if err != nil {
		return "", err
	}
	n, err := newNode(id, network, bind, "Bootstrap")
	if err != nil {
		return "", err
	}
	addresses := []string{advertised}
	if advertised == "" {
		addresses = nil
	}
	boot, err := n.e.Invitation(addresses, time.Time{})
	if err != nil {
		n.close()
		return "", err
	}
	encoded, err := boot.Encode()
	if err != nil {
		n.close()
		return "", err
	}
	go func() { <-ctx.Done(); n.close() }()
	return (invite{Version: version, Kind: "network", Network: network, Boot: encoded}).link(), nil
}

type action struct {
	Kind   string `json:"kind"`
	Link   string `json:"link,omitempty"`
	Name   string `json:"name,omitempty"`
	Stream string `json:"stream,omitempty"`
	To     string `json:"to,omitempty"`
	Call   string `json:"call,omitempty"`
	SDP    string `json:"sdp,omitempty"`
}

func (s *Server) act(a action) error {
	if a.Kind == "join" {
		return s.Join(a.Link, a.Name)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.node
	if n == nil {
		return errors.New("join a network first")
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	r := record{Kind: a.Kind, Stream: a.Stream, To: a.To, Call: a.Call, SDP: a.SDP}
	switch a.Kind {
	case "start":
		if s.options.Role != "creator" {
			return errors.New("broadcasting requires the creator client")
		}
		if n.live == "" {
			n.live = newStreamID()
		}
		n.uiSeen = time.Now()
		_ = n.publish(record{Kind: "live", Stream: n.live})
	case "stop":
		n.live = ""
		_ = n.publish(record{Kind: "live"})
	case "watching":
		if s.options.Role != "viewer" {
			return errors.New("watching requires the viewer client")
		}
		r.Version, r.Network, r.At = version, n.network.Network, time.Now().UnixMilli()
		if !r.valid(n.network.Network, time.Now()) || r.To == n.id {
			return errors.New("invalid watch target")
		}
		n.watching = r
		n.uiSeen = time.Now()
		_ = n.publish(r)
	case "offer", "answer", "bye":
		if len(n.e.Peers()) == 0 {
			return errors.New("no authenticated peer connection for signaling")
		}
		if a.Kind == "offer" && (s.options.Role != "viewer" || n.streams[r.To].Stream != r.Stream) {
			return errors.New("broadcast is no longer discoverable")
		}
		if a.Kind == "answer" && (s.options.Role != "creator" || n.live != r.Stream) {
			return errors.New("broadcast has ended")
		}
		return n.publish(r)
	default:
		return errors.New("unsupported action")
	}
	return nil
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(assets, "web")
	mux.Handle("GET /", http.FileServerFS(static))
	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		state := snapshot{People: []person{}, Live: []broadcast{}}
		if s.node != nil {
			state = s.node.status()
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(struct {
			snapshot
			Role string `json:"role"`
			STUN string `json:"stun"`
		}{state, s.options.Role, s.options.STUN})
	})
	mux.HandleFunc("POST /api/action", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != "http://"+s.host || r.Header.Get("Content-Type") != "application/json" {
			http.Error(w, "unexpected request origin or content type", http.StatusForbidden)
			return
		}
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, engine.MaxMessageSize))
		var a action
		if err != nil || decode(data, &a) != nil {
			http.Error(w, "invalid action", 400)
			return
		}
		if err := s.act(a); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("GET /api/qr", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.node == nil {
			http.NotFound(w, r)
			return
		}
		s.node.mu.Lock()
		i := s.node.network
		if r.URL.Query().Get("kind") == "stream" && s.node.live != "" {
			i.Kind, i.Creator, i.Stream = "stream", s.node.id, s.node.live
		} else if r.URL.Query().Get("kind") != "network" {
			s.node.mu.Unlock()
			http.NotFound(w, r)
			return
		}
		s.node.mu.Unlock()
		png, err := qrcode.Encode(i.link(), qrcode.Medium, 512)
		if err != nil {
			http.Error(w, "link too long for QR", 400)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(png)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != s.host || (r.Header.Get("Sec-Fetch-Site") != "" && r.Header.Get("Sec-Fetch-Site") != "same-origin" && strings.HasPrefix(r.URL.Path, "/api/")) {
			http.Error(w, "unexpected request host", 403)
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; object-src 'none'; base-uri 'none'; media-src 'self' blob:")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}

func LANScopes() []string {
	return []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7"}
}
