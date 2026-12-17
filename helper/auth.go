package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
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

const discordTokenURL = "https://discord.com/api/oauth2/token"

// tokenEndpoint is swapped out in tests.
var tokenEndpoint = discordTokenURL

// exchangeToken calls Discord's OAuth2 token endpoint directly with the app's
// client secret.
func exchangeToken(cfg Config, params url.Values) (*tokenSet, error) {
	params.Set("client_id", cfg.ClientID)
	params.Set("client_secret", cfg.ClientSecret)
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.PostForm(tokenEndpoint, params)
	if err != nil {
		return nil, fmt.Errorf("could not reach Discord: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, &tokenError{status: resp.StatusCode, body: strings.TrimSpace(string(raw))}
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

type tokenError struct {
	status int
	body   string
}

func (e *tokenError) Error() string {
	return fmt.Sprintf("discord token exchange failed (%d): %s", e.status, e.body)
}

// exchangeCode swaps the AUTHORIZE code for tokens. RPC codes are usually
// exchanged without a redirect_uri; if Discord asks for one, retry with
// http://localhost, which must then be listed under OAuth2 > Redirects.
func exchangeCode(cfg Config, code string) (*tokenSet, error) {
	t, err := exchangeToken(cfg, url.Values{"grant_type": {"authorization_code"}, "code": {code}})
	var te *tokenError
	if errors.As(err, &te) && strings.Contains(strings.ToLower(te.body), "redirect") {
		t, err = exchangeToken(cfg, url.Values{
			"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {"http://localhost"},
		})
	}
	return t, err
}

// authenticate logs the RPC connection in, reusing or refreshing a saved token
// when possible and falling back to Discord's in-app approval prompt.
func authenticate(r *RPC, cfg Config, onPrompt func(), onUser func(id string)) error {
	tryAuth := func(t *tokenSet) error {
		data, err := r.Request("AUTHENTICATE", map[string]string{"access_token": t.AccessToken}, "")
		if err != nil {
			return err
		}
		var resp struct {
			User struct {
				ID string `json:"id"`
			} `json:"user"`
		}
		if json.Unmarshal(data, &resp) == nil && resp.User.ID != "" {
			onUser(resp.User.ID)
		}
		return nil
	}

	if t := loadToken(); t != nil {
		if time.Until(t.ExpiresAt) > time.Hour {
			if err := tryAuth(t); err == nil {
				return nil
			}
		}
		if t.RefreshToken != "" {
			if nt, err := exchangeToken(cfg, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {t.RefreshToken}}); err == nil {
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
	t, err := exchangeCode(cfg, resp.Code)
	if err != nil {
		return err
	}
	if err := tryAuth(t); err != nil {
		return fmt.Errorf("authenticate failed: %w", err)
	}
	return saveToken(t)
}
