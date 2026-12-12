package main

import (
	"context"
	"embed"
	"encoding/json"
	"io/fs"
	"net/http"
	"time"

	"github.com/coder/websocket"
)

//go:embed overlay
var overlayFiles embed.FS

func newServer(st *State) http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(overlayFiles, "overlay")
	mux.Handle("/", http.FileServer(http.FS(sub)))

	mux.HandleFunc("/state", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(st.Snapshot())
	})

	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		// Default origin check: only pages served by this helper can connect,
		// so other websites can't read your voice channel.
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		ctx := c.CloseRead(r.Context())

		updates, unsubscribe := st.Subscribe()
		defer unsubscribe()

		first, _ := json.Marshal(st.Snapshot())
		if write(ctx, c, first) != nil {
			return
		}
		ping := time.NewTicker(30 * time.Second)
		defer ping.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case b := <-updates:
				if write(ctx, c, b) != nil {
					return
				}
			case <-ping.C:
				pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
				err := c.Ping(pctx)
				cancel()
				if err != nil {
					return
				}
			}
		}
	})
	return mux
}

func write(ctx context.Context, c *websocket.Conn, b []byte) error {
	wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return c.Write(wctx, websocket.MessageText, b)
}
