package main

import (
	"encoding/json"
	"log"
	"strings"
	"time"
)

var channelEvents = []string{
	"VOICE_STATE_CREATE", "VOICE_STATE_UPDATE", "VOICE_STATE_DELETE",
	"SPEAKING_START", "SPEAKING_STOP",
}

// runDiscordLoop keeps a connection to Discord alive forever, reconnecting
// whenever Discord is closed or restarted.
func runDiscordLoop(cfg Config, st *State) {
	for {
		err := runSession(cfg, st)
		if err != nil {
			log.Printf("session ended: %v", err)
		}
		time.Sleep(5 * time.Second)
	}
}

func runSession(cfg Config, st *State) error {
	conn, err := dialDiscord()
	if err != nil {
		st.SetStatus("discord_offline", "")
		return err
	}
	r := newRPC(conn)
	defer r.Close()

	if err := r.Handshake(cfg.ClientID); err != nil {
		st.SetStatus("error", "handshake failed: "+err.Error())
		return err
	}
	if err := authenticate(r, cfg, func() { st.SetStatus("authorizing", "") }); err != nil {
		msg := err.Error()
		if strings.Contains(msg, "4006") || strings.Contains(strings.ToLower(msg), "not authorized") {
			msg += " (is your account added as an app tester?)"
		}
		st.SetStatus("error", msg)
		time.Sleep(25 * time.Second) // avoid spamming the approval prompt
		return err
	}
	st.SetStatus("connected", "")
	log.Printf("authenticated with Discord")

	if err := r.Subscribe("VOICE_CHANNEL_SELECT", map[string]any{}); err != nil {
		st.SetStatus("error", "subscribe failed: "+err.Error())
		return err
	}

	current := ""
	switchTo := func(ch *rpcChannel) {
		if current != "" {
			for _, e := range channelEvents {
				_ = r.Unsubscribe(e, map[string]string{"channel_id": current})
			}
		}
		current = ""
		if ch != nil && ch.ID != "" {
			current = ch.ID
			for _, e := range channelEvents {
				if err := r.Subscribe(e, map[string]string{"channel_id": current}); err != nil {
					log.Printf("subscribe %s: %v", e, err)
				}
			}
		} else {
			ch = nil
		}
		st.SetChannel(ch)
	}

	data, err := r.Request("GET_SELECTED_VOICE_CHANNEL", map[string]any{}, "")
	if err != nil {
		return err
	}
	switchTo(parseChannel(data))

	for {
		select {
		case <-r.Done():
			return r.Err()
		case ev := <-r.Events:
			switch ev.Evt {
			case "VOICE_CHANNEL_SELECT":
				var d struct {
					ChannelID *string `json:"channel_id"`
				}
				_ = json.Unmarshal(ev.Data, &d)
				if d.ChannelID == nil || *d.ChannelID == "" {
					switchTo(nil)
					continue
				}
				data, err := r.Request("GET_CHANNEL", map[string]string{"channel_id": *d.ChannelID}, "")
				if err != nil {
					log.Printf("GET_CHANNEL: %v", err)
					continue
				}
				switchTo(parseChannel(data))
			case "VOICE_STATE_CREATE", "VOICE_STATE_UPDATE":
				var vs rpcVoiceState
				if json.Unmarshal(ev.Data, &vs) == nil {
					st.Upsert(vs)
				}
			case "VOICE_STATE_DELETE":
				var vs rpcVoiceState
				if json.Unmarshal(ev.Data, &vs) == nil {
					st.Remove(vs.User.ID)
				}
			case "SPEAKING_START", "SPEAKING_STOP":
				var d struct {
					UserID string `json:"user_id"`
				}
				if json.Unmarshal(ev.Data, &d) == nil {
					st.SetSpeaking(d.UserID, ev.Evt == "SPEAKING_START")
				}
			}
		}
	}
}

func parseChannel(data json.RawMessage) *rpcChannel {
	if len(data) == 0 || string(data) == "null" {
		return nil
	}
	var ch rpcChannel
	if json.Unmarshal(data, &ch) != nil || ch.ID == "" {
		return nil
	}
	return &ch
}
