//go:build !windows

package main

import (
	"fmt"
	"log"
	"os"
)

// No tray outside Windows yet: just keep running and log the overlay URL.
func runTray(cfg Config, st *State) {
	onStateChange = func() { log.Print(st.StatusLine()) }
	fmt.Println("Overlay URL:", cfg.OverlayURL())
	select {}
}

func fatal(msg string) {
	log.Print(msg)
	os.Exit(1)
}
