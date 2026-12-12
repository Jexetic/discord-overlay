package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// Config is the user's own Discord app details, entered on the setup page and
// saved to %APPDATA%\DiscordVoiceOverlay\config.json.
type Config struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	Port         int    `json:"port"`
}

func (c Config) Complete() bool     { return c.ClientID != "" && c.ClientSecret != "" }
func (c Config) OverlayURL() string { return fmt.Sprintf("http://127.0.0.1:%d/", c.Port) }
func (c Config) SetupURL() string   { return c.OverlayURL() + "setup.html" }
func configPath() string            { return filepath.Join(configDir(), "config.json") }

var clientIDPattern = regexp.MustCompile(`^[0-9]{15,22}$`)

// ConfigStore holds the live config and wakes the Discord loop when it changes.
type ConfigStore struct {
	mu      sync.Mutex
	cfg     Config
	changed chan struct{}
}

func loadConfigStore() *ConfigStore {
	cfg := Config{Port: 47823}
	if b, err := os.ReadFile(configPath()); err == nil {
		_ = json.Unmarshal(b, &cfg)
		if cfg.Port == 0 {
			cfg.Port = 47823
		}
	}
	flag.StringVar(&cfg.ClientID, "client-id", cfg.ClientID, "Discord application client ID")
	flag.StringVar(&cfg.ClientSecret, "client-secret", cfg.ClientSecret, "Discord application client secret")
	flag.IntVar(&cfg.Port, "port", cfg.Port, "local port for the overlay")
	flag.Parse()
	return &ConfigStore{cfg: cfg, changed: make(chan struct{})}
}

func (s *ConfigStore) Get() Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

// Changed returns a channel that is closed the next time the config changes.
func (s *ConfigStore) Changed() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.changed
}

// SetApp validates and saves new app details. An empty secret keeps the
// current one, so the page never needs to show it.
func (s *ConfigStore) SetApp(clientID, clientSecret string) error {
	clientID, clientSecret = strings.TrimSpace(clientID), strings.TrimSpace(clientSecret)
	if !clientIDPattern.MatchString(clientID) {
		return fmt.Errorf("the Client ID should be a long number")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.cfg
	if next.ClientID != clientID {
		clearToken() // a saved login belongs to the old app
	}
	next.ClientID = clientID
	if clientSecret != "" {
		next.ClientSecret = clientSecret
	}
	if next.ClientSecret == "" {
		return fmt.Errorf("enter the Client Secret")
	}
	b, _ := json.MarshalIndent(next, "", "  ")
	if err := os.WriteFile(configPath(), b, 0o600); err != nil {
		return err
	}
	s.cfg = next
	close(s.changed)
	s.changed = make(chan struct{})
	return nil
}
