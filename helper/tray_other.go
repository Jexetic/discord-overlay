//go:build !windows

package main

import (
	"fmt"
	"log"
	"os"
)

// No tray outside Windows yet: just keep running and log the overlay URL.
func runTray(store *ConfigStore, st *State) {
	onStateChange = func() { log.Print(st.StatusLine()) }
	fmt.Println("Settings:", store.Get().SetupURL())
	select {}
}

func fatal(msg string) {
	log.Print(msg)
	os.Exit(1)
}
