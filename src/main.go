//go:build linux

// Command appvpn serves App VPN: the FygoOS window (Unix socket) and the
// port from the package settings, both through gateway-fygoos.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	gateway "github.com/ValentinDoche/gateway-fygoos"

	"appvpn-fygoos/appvpn"
)

func main() {
	socket := flag.String("socket", "app.sock", "Unix socket for the FygoOS gateway")
	prefix := flag.String("prefix", "/app/appvpn", "gateway path prefix")
	settings := flag.String("settings", "settings", "port settings (port_access=, port=)")
	state := flag.String("state", ".", "folder for config.json")
	apps := flag.String("apps", "/var/apps", "installed FygoOS apps")
	name := flag.String("appname", "appvpn", "our own appname, left out of the app list")
	socketUIDs := flag.String("socket-uids", "", "UIDs allowed to use the API through the socket, besides root (e.g. 123,456)")
	cleanup := flag.Bool("cleanup", false, "remove the tunnel, all network rules, kill switch included, and the file of -boot-block, then exit")
	down := flag.Bool("down", false, "take the tunnel down after a crash, as a normal stop does (the kill switch keeps blocking), then exit")
	boot := flag.String("boot", "", "block the apps of this file, written by -boot-block, before the network and App VPN start, then exit")
	bootBlock := flag.String("boot-block", "", "file to keep up to date for -boot (empty: none)")
	probe := flag.Bool("probe", false, "print what the internet sees from this user (JSON), then exit")
	flag.Parse()
	flag.Visit(func(f *flag.Flag) {
		// Not the server, which would be started without its settings.
		if f.Name == "boot" && *boot == "" {
			log.Fatal("-boot: which file?")
		}
	})
	if err := appvpn.PrepareProcess(); err != nil {
		log.Printf("process: %v", err)
	}

	switch {
	case *probe:
		if err := json.NewEncoder(os.Stdout).Encode(appvpn.Probe(context.Background())); err != nil {
			os.Exit(1)
		}
		return
	case *boot != "":
		if err := appvpn.Boot(*boot); err != nil {
			log.Fatal(err)
		}
		return
	case *cleanup:
		if err := appvpn.Cleanup(*bootBlock); err != nil {
			log.Fatal(err)
		}
		return
	}

	uids, err := appvpn.ParseUIDs(*socketUIDs)
	if err != nil {
		log.Fatalf("-socket-uids: %v", err)
	}
	access := appvpn.NewAccess(gateway.PeerUID, uids)

	// One server at a time: two would fight over the tunnel and the rules.
	lock, err := os.OpenFile(filepath.Join(*state, "server.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		log.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		log.Fatalf("another App VPN server is running: %v", err)
	}

	if *down {
		if err := appvpn.Down(*state); err != nil {
			log.Fatal(err)
		}
		return
	}

	m, err := appvpn.New(appvpn.Options{StateDir: *state, AppsDir: *apps, AppName: *name, BootBlock: *bootBlock})
	if err != nil {
		log.Printf("settings: %v", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	go appvpn.KeepLog(ctx, *state)
	m.Start(ctx)
	err = gateway.Serve(ctx, appvpn.Handler(m, *prefix, access), *socket, *settings)
	m.Stop()
	if err != nil {
		log.Fatal(err)
	}
}
