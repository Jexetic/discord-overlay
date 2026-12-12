package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var rpcScopes = []string{"rpc", "rpc.voice.read"}

type tokenSet struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ExpiresAt    time.Time `json:"expires_at"`
}

func configDir() string {
	base, err := os.UserConfigDir()
	if err != nil {
		base = "."
	}
	dir := filepath.Join(base, "DiscordVoiceOverlay")
	_ = os.MkdirAll(dir, 0o700)
	return dir
}

func tokenPath() string { return filepath.Join(configDir(), "token.json") }

func loadToken() *tokenSet {
	b, err := os.ReadFile(tokenPath())
	if err != nil {
		return nil
	}
	var t tokenSet
	if json.Unmarshal(b, &t) != nil || t.AccessToken == "" {
		return nil
	}
	return &t
}

func saveToken(t *tokenSet) error {
	b, _ := json.MarshalIndent(t, "", "  ")
	return os.WriteFile(tokenPath(), b, 0o600)
}

func clearToken() { _ = os.Remove(tokenPath()) }

// callTokenService sends a code or refresh token to the Cloudflare Worker,
// which adds the client secret and calls Discord.
func callTokenService(tokenURL string, body map[string]string) (*tokenSet, error) {
	if tokenURL == "" {
		return nil, errors.New("no token service URL configured")
	}
	payload, _ := json.Marshal(body)
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Post(strings.TrimRight(tokenURL, "/")+"/token", "application/json", bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("token service unreachable: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("token service returned %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var r struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
	}
	if err := json.Unmarshal(raw, &r); err != nil || r.AccessToken == "" {
		return nil, fmt.Errorf("unexpected token response: %s", strings.TrimSpace(string(raw)))
	}
	return &tokenSet{
		AccessToken:  r.AccessToken,
		RefreshToken: r.RefreshToken,
		ExpiresAt:    time.Now().Add(time.Duration(r.ExpiresIn) * time.Second),
	}, nil
}

// authenticate logs the RPC connection in, reusing or refreshing a saved token
// when possible and falling back to Discord's in-app approval prompt.
func authenticate(r *RPC, cfg Config, onPrompt func()) error {
	tryAuth := func(t *tokenSet) error {
		_, err := r.Request("AUTHENTICATE", map[string]string{"access_token": t.AccessToken}, "")
		return err
	}

	if t := loadToken(); t != nil {
		if time.Until(t.ExpiresAt) > time.Hour {
			if err := tryAuth(t); err == nil {
				return nil
			}
		}
		if t.RefreshToken != "" {
			if nt, err := callTokenService(cfg.TokenURL, map[string]string{"refresh_token": t.RefreshToken}); err == nil {
				if err := tryAuth(nt); err == nil {
					return saveToken(nt)
				}
			}
		}
		clearToken()
	}

	// Ask Discord to show its approval prompt. This waits until the user answers.
	onPrompt()
	data, err := r.Request("AUTHORIZE", map[string]any{
		"client_id": cfg.ClientID,
		"scopes":    rpcScopes,
	}, "")
	if err != nil {
		return fmt.Errorf("authorization failed: %w", err)
	}
	var resp struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(data, &resp); err != nil || resp.Code == "" {
		return errors.New("discord did not return an authorization code")
	}
	t, err := callTokenService(cfg.TokenURL, map[string]string{"code": resp.Code})
	if err != nil {
		return err
	}
	if err := tryAuth(t); err != nil {
		return fmt.Errorf("authenticate failed: %w", err)
	}
	return saveToken(t)
}
