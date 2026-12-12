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

func newServer(st *State, store *ConfigStore) http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(overlayFiles, "overlay")
	mux.Handle("/", http.FileServer(http.FS(sub)))

	mux.HandleFunc("/state", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(st.Snapshot())
	})

	// App details for the setup page. The secret is never sent back out.
	mux.HandleFunc("/config", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			// Only this helper's own page may change settings.
			if r.Header.Get("Origin") != "http://"+r.Host {
				http.Error(w, `{"error":"forbidden"}`, http.StatusForbidden)
				return
			}
			var body struct {
				ClientID     string `json:"client_id"`
				ClientSecret string `json:"client_secret"`
			}
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
				http.Error(w, `{"error":"invalid request"}`, http.StatusBadRequest)
				return
			}
			if err := store.SetApp(body.ClientID, body.ClientSecret); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
		}
		cfg := store.Get()
		_ = json.NewEncoder(w).Encode(map[string]any{"client_id": cfg.ClientID, "has_secret": cfg.ClientSecret != ""})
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
