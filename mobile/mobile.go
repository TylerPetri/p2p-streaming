// Package mobile provides the minimal gomobile binding for the Android shell.
package mobile

import "github.com/TylerPetri/p2p-streaming/internal/stream"

type App struct{ server *stream.Server }

func Start(filesDir, stun string) (*App, error) {
	server, err := stream.Start(stream.Options{StateDir: filesDir, Role: "creator", STUN: stun, AllowedCIDRs: stream.LANScopes()})
	if err != nil {
		return nil, err
	}
	return &App{server: server}, nil
}

func (a *App) URL() string { return a.server.URL() }
func (a *App) Close()      { a.server.Close() }
