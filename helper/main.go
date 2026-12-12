package main

import (
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
)

var version = "dev"

func main() {
	store := loadConfigStore()
	cfg := store.Get()

	logFile, err := os.OpenFile(filepath.Join(configDir(), "helper.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err == nil {
		log.SetOutput(io.MultiWriter(logFile, os.Stderr))
	}
	log.Printf("Discord Voice Overlay %s starting; overlay at %s", version, cfg.OverlayURL())

	// Binding the port also keeps a second copy from starting.
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", cfg.Port))
	if err != nil {
		fatal(fmt.Sprintf("Could not use port %d. Is the overlay helper already running?\n\n%v", cfg.Port, err))
	}

	st := newState()
	go runDiscordLoop(store, st)
	go func() {
		if err := http.Serve(ln, newServer(st, store)); err != nil {
			fatal(err.Error())
		}
	}()

	runTray(store, st) // blocks until Quit
}
