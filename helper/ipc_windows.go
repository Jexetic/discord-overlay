//go:build windows

package main

import (
	"fmt"
	"net"
	"time"

	"github.com/Microsoft/go-winio"
)

// dialDiscord connects to the first Discord client pipe that answers.
func dialDiscord() (net.Conn, error) {
	timeout := 2 * time.Second
	var lastErr error
	for i := 0; i < 10; i++ {
		c, err := winio.DialPipe(fmt.Sprintf(`\\.\pipe\discord-ipc-%d`, i), &timeout)
		if err == nil {
			return c, nil
		}
		lastErr = err
	}
	return nil, fmt.Errorf("discord is not running (%v)", lastErr)
}
