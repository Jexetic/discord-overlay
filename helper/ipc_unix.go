//go:build !windows

package main

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
)

// dialDiscord connects to the Discord IPC socket on Linux/macOS. Only Windows is
// supported for now, but this keeps the helper buildable and testable elsewhere.
func dialDiscord() (net.Conn, error) {
	var dirs []string
	for _, env := range []string{"XDG_RUNTIME_DIR", "TMPDIR", "TMP", "TEMP"} {
		if v := os.Getenv(env); v != "" {
			dirs = append(dirs, v)
		}
	}
	dirs = append(dirs, "/tmp")
	var lastErr error
	for _, d := range dirs {
		for _, sub := range []string{"", "app/com.discordapp.Discord", "snap.discord"} {
			for i := 0; i < 10; i++ {
				c, err := net.Dial("unix", filepath.Join(d, sub, fmt.Sprintf("discord-ipc-%d", i)))
				if err == nil {
					return c, nil
				}
				lastErr = err
			}
		}
	}
	return nil, fmt.Errorf("discord is not running (%v)", lastErr)
}
