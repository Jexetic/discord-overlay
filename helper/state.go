package main

import (
	"encoding/json"
	"fmt"
	"strconv"
	"sync"
)

// Shapes of the RPC payloads we read.

type rpcUser struct {
	ID         string `json:"id"`
	Username   string `json:"username"`
	GlobalName string `json:"global_name"`
	Avatar     string `json:"avatar"`
	Bot        bool   `json:"bot"`
}

type rpcVoiceState struct {
	Nick       string `json:"nick"`
	Mute       bool   `json:"mute"` // locally muted by you
	User       rpcUser
	VoiceState struct {
		Mute     bool `json:"mute"`
		Deaf     bool `json:"deaf"`
		SelfMute bool `json:"self_mute"`
		SelfDeaf bool `json:"self_deaf"`
		Suppress bool `json:"suppress"`
	} `json:"voice_state"`
}

type rpcChannel struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	GuildID     string          `json:"guild_id"`
	VoiceStates []rpcVoiceState `json:"voice_states"`
}

// What the overlay page receives.

type Member struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Username  string `json:"username"`
	AvatarURL string `json:"avatarUrl"`
	Muted     bool   `json:"muted"`
	Deafened  bool   `json:"deafened"`
	Speaking  bool   `json:"speaking"`
	Bot       bool   `json:"bot"`
}

type ChannelInfo struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	GuildID string `json:"guildId"`
}

type Snapshot struct {
	Status  string       `json:"status"` // starting | needs_setup | discord_offline | authorizing | connected | error
	Message string       `json:"message,omitempty"`
	SelfID  string       `json:"selfId,omitempty"`
	Channel *ChannelInfo `json:"channel"`
	Members []Member     `json:"members"`
}

type State struct {
	mu      sync.Mutex
	status  string
	message string
	selfID  string
	channel *ChannelInfo
	order   []string
	members map[string]*Member

	subsMu sync.Mutex
	subs   map[chan []byte]struct{}
}

func newState() *State {
	return &State{status: "starting", members: map[string]*Member{}, subs: map[chan []byte]struct{}{}}
}

func avatarURL(u rpcUser) string {
	if u.Avatar != "" {
		ext := "png"
		if len(u.Avatar) > 2 && u.Avatar[:2] == "a_" {
			ext = "gif"
		}
		return fmt.Sprintf("https://cdn.discordapp.com/avatars/%s/%s.%s?size=128", u.ID, u.Avatar, ext)
	}
	idx := 0
	if id, err := strconv.ParseUint(u.ID, 10, 64); err == nil {
		idx = int((id >> 22) % 6)
	}
	return fmt.Sprintf("https://cdn.discordapp.com/embed/avatars/%d.png", idx)
}

func memberFrom(vs rpcVoiceState, prev *Member) *Member {
	name := vs.Nick
	if name == "" {
		name = vs.User.GlobalName
	}
	if name == "" {
		name = vs.User.Username
	}
	m := &Member{
		ID:        vs.User.ID,
		Name:      name,
		Username:  vs.User.Username,
		AvatarURL: avatarURL(vs.User),
		Muted:     vs.VoiceState.Mute || vs.VoiceState.SelfMute || vs.VoiceState.Suppress,
		Deafened:  vs.VoiceState.Deaf || vs.VoiceState.SelfDeaf,
		Bot:       vs.User.Bot,
	}
	if prev != nil {
		m.Speaking = prev.Speaking
	}
	return m
}

func (s *State) SetStatus(status, message string) {
	s.mu.Lock()
	s.status, s.message = status, message
	if status != "connected" {
		s.channel = nil
		s.order = nil
		s.members = map[string]*Member{}
	}
	s.mu.Unlock()
	s.broadcast()
}

func (s *State) SetSelf(id string) {
	s.mu.Lock()
	s.selfID = id
	s.mu.Unlock()
}

func (s *State) SetChannel(ch *rpcChannel) {
	s.mu.Lock()
	s.order = nil
	s.members = map[string]*Member{}
	if ch == nil {
		s.channel = nil
	} else {
		s.channel = &ChannelInfo{ID: ch.ID, Name: ch.Name, GuildID: ch.GuildID}
		for _, vs := range ch.VoiceStates {
			if vs.User.ID == "" {
				continue
			}
			s.members[vs.User.ID] = memberFrom(vs, nil)
			s.order = append(s.order, vs.User.ID)
		}
	}
	s.mu.Unlock()
	s.broadcast()
}

func (s *State) Upsert(vs rpcVoiceState) {
	if vs.User.ID == "" {
		return
	}
	s.mu.Lock()
	prev, ok := s.members[vs.User.ID]
	s.members[vs.User.ID] = memberFrom(vs, prev)
	if !ok {
		s.order = append(s.order, vs.User.ID)
	}
	s.mu.Unlock()
	s.broadcast()
}

func (s *State) Remove(userID string) {
	s.mu.Lock()
	delete(s.members, userID)
	for i, id := range s.order {
		if id == userID {
			s.order = append(s.order[:i], s.order[i+1:]...)
			break
		}
	}
	s.mu.Unlock()
	s.broadcast()
}

func (s *State) SetSpeaking(userID string, speaking bool) {
	s.mu.Lock()
	m, ok := s.members[userID]
	changed := ok && m.Speaking != speaking
	if changed {
		m.Speaking = speaking
	}
	s.mu.Unlock()
	if changed {
		s.broadcast()
	}
}

func (s *State) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	snap := Snapshot{Status: s.status, Message: s.message, SelfID: s.selfID, Members: []Member{}}
	if s.channel != nil {
		c := *s.channel
		snap.Channel = &c
	}
	for _, id := range s.order {
		if m, ok := s.members[id]; ok {
			snap.Members = append(snap.Members, *m)
		}
	}
	return snap
}

func (s *State) StatusLine() string {
	snap := s.Snapshot()
	switch snap.Status {
	case "connected":
		if snap.Channel == nil {
			return "Connected, not in a voice channel"
		}
		return fmt.Sprintf("In %s (%d)", snap.Channel.Name, len(snap.Members))
	case "needs_setup":
		return "Enter your Discord app details"
	case "discord_offline":
		return "Waiting for Discord..."
	case "authorizing":
		return "Approve the prompt in Discord"
	case "error":
		return "Error: " + snap.Message
	default:
		return "Starting..."
	}
}

// Subscribe returns a channel that receives a JSON snapshot on every change.
func (s *State) Subscribe() (chan []byte, func()) {
	ch := make(chan []byte, 8)
	s.subsMu.Lock()
	s.subs[ch] = struct{}{}
	s.subsMu.Unlock()
	return ch, func() {
		s.subsMu.Lock()
		delete(s.subs, ch)
		s.subsMu.Unlock()
	}
}

func (s *State) broadcast() {
	b, _ := json.Marshal(s.Snapshot())
	s.subsMu.Lock()
	defer s.subsMu.Unlock()
	for ch := range s.subs {
		select {
		case ch <- b:
		default:
			// Slow client: drop the oldest queued update and push the newest.
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- b:
			default:
			}
		}
	}
	if onStateChange != nil {
		onStateChange()
	}
}

var onStateChange func()
