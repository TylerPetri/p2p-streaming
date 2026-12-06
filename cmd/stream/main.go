package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"

	"github.com/TylerPetri/p2p-networking-project/engine"
	"github.com/TylerPetri/p2p-streaming/internal/stream"
)

func main() {
	base, err := os.UserConfigDir()
	if err != nil {
		log.Fatal(err)
	}
	role := flag.String("role", "viewer", "viewer, creator (desktop testing), or seed")
	dir := flag.String("state", "", "private identity directory")
	port := flag.String("ui", "127.0.0.1:0", "loopback UI address")
	bind := flag.String("bind", "", "engine TCP listen address")
	stun := flag.String("stun", "stun:stun.l.google.com:19302", "optional STUN URI; empty uses LAN candidates")
	advertise := flag.String("advertise", "", "seed's reachable numeric address and TCP port")
	network := flag.String("network", "", "existing overlay ID when replacing a seed")
	link := flag.String("invite", "", "preload an invite")
	name := flag.String("name", "", "display name for a preloaded invite")
	open := flag.Bool("open", false, "open UI in the default macOS browser")
	loopback := flag.Bool("allow-loopback", false, "allow loopback bootstrap for local tests")
	flag.Parse()
	if *dir == "" {
		*dir = filepath.Join(base, "p2p-streaming", *role)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *role == "seed" {
		if *bind == "" {
			*bind = "0.0.0.0:9230"
		}
		if *advertise == "" {
			log.Fatal("seed requires -advertise")
		}
		if *network == "" {
			*network, err = engine.NewNetworkID()
			if err != nil {
				log.Fatal(err)
			}
		}
		log.Printf("Network ID: %s", *network)
		url, err := stream.Seed(ctx, *dir, *bind, *advertise, *network)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(url)
		<-ctx.Done()
		return
	}
	scopes := stream.LANScopes()
	if *loopback {
		scopes = append(scopes, "127.0.0.0/8", "::1/128")
	}
	server, err := stream.Start(stream.Options{StateDir: *dir, Role: *role, HTTP: *port, Bind: *bind, STUN: *stun, AllowedCIDRs: scopes})
	if err != nil {
		log.Fatal(err)
	}
	defer server.Close()
	if *link != "" {
		if *name == "" {
			*name = "Mac viewer"
		}
		if err := server.Join(*link, *name); err != nil {
			log.Fatal(err)
		}
	}
	fmt.Println(server.URL())
	if *open && runtime.GOOS == "darwin" {
		if err := exec.Command("open", server.URL()).Run(); err != nil {
			log.Print(err)
		}
	}
	<-ctx.Done()
}
