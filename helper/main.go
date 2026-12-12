package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
)

// Defaults baked in at build time with:
//
//	go build -ldflags "-X main.defaultClientID=... -X main.defaultClientSecret=..."
var (
	defaultClientID     = ""
	defaultClientSecret = ""
	version             = "dev"
)

type Config struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	Port         int    `json:"port"`
}

// loadConfig merges build defaults, then %APPDATA%\DiscordVoiceOverlay\config.json,
// then command-line flags.
func loadConfig() Config {
	cfg := Config{ClientID: defaultClientID, ClientSecret: defaultClientSecret, Port: 47823}
	if b, err := os.ReadFile(filepath.Join(configDir(), "config.json")); err == nil {
		var fileCfg Config
		if json.Unmarshal(b, &fileCfg) == nil {
			if fileCfg.ClientID != "" {
				cfg.ClientID = fileCfg.ClientID
			}
			if fileCfg.ClientSecret != "" {
				cfg.ClientSecret = fileCfg.ClientSecret
			}
			if fileCfg.Port != 0 {
				cfg.Port = fileCfg.Port
			}
		}
	}
	flag.StringVar(&cfg.ClientID, "client-id", cfg.ClientID, "Discord application client ID")
	flag.StringVar(&cfg.ClientSecret, "client-secret", cfg.ClientSecret, "Discord application client secret")
	flag.IntVar(&cfg.Port, "port", cfg.Port, "local port for the overlay")
	flag.Parse()
	return cfg
}

func (c Config) OverlayURL() string { return fmt.Sprintf("http://127.0.0.1:%d/", c.Port) }

func main() {
	cfg := loadConfig()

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
	if cfg.ClientID == "" || cfg.ClientSecret == "" {
		st.SetStatus("error", "missing client ID or client secret; see README")
	} else {
		go runDiscordLoop(cfg, st)
	}
	go func() {
		if err := http.Serve(ln, newServer(st)); err != nil {
			fatal(err.Error())
		}
	}()

	runTray(cfg, st) // blocks until Quit
}
