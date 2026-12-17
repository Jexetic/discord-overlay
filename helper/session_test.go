//go:build !windows

package main

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

// fakeDiscord plays the Discord client's side of the IPC socket.
type fakeDiscord struct {
	t    *testing.T
	conn net.Conn
}

func (f *fakeDiscord) read() (uint32, map[string]any) {
	hdr := make([]byte, 8)
	if _, err := io.ReadFull(f.conn, hdr); err != nil {
		return 0, nil
	}
	buf := make([]byte, binary.LittleEndian.Uint32(hdr[4:]))
	io.ReadFull(f.conn, buf)
	var m map[string]any
	json.Unmarshal(buf, &m)
	return binary.LittleEndian.Uint32(hdr[:4]), m
}

func (f *fakeDiscord) send(m map[string]any) {
	b, _ := json.Marshal(m)
	hdr := make([]byte, 8)
	binary.LittleEndian.PutUint32(hdr[:4], opFrame)
	binary.LittleEndian.PutUint32(hdr[4:], uint32(len(b)))
	f.conn.Write(append(hdr, b...))
}

func voiceState(id, name string) map[string]any {
	return map[string]any{
		"nick": name, "mute": false,
		"user":        map[string]any{"id": id, "username": name, "avatar": ""},
		"voice_state": map[string]any{"self_mute": false, "self_deaf": false},
	}
}

func TestSessionFollowsVoiceChannel(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("XDG_CONFIG_HOME", dir) // keep tokens out of the real config dir
	t.Setenv("HOME", dir)
	ln, err := net.Listen("unix", filepath.Join(dir, "discord-ipc-0"))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Form.Get("code") != "abc" || r.Form.Get("client_secret") != "shh" {
			w.WriteHeader(400)
			return
		}
		w.Write([]byte(`{"access_token":"tok","refresh_token":"ref","expires_in":604800}`))
	}))
	defer tokenSrv.Close()

	channels := map[string]map[string]any{
		"c1": {"id": "c1", "name": "General", "guild_id": "g", "voice_states": []any{voiceState("1", "Me"), voiceState("2", "Sam")}},
		"c2": {"id": "c2", "name": "Gaming", "guild_id": "g", "voice_states": []any{voiceState("1", "Me")}},
	}
	subscribed := make(chan string, 32)

	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		f := &fakeDiscord{t: t, conn: c}
		f.read() // handshake
		f.send(map[string]any{"cmd": "DISPATCH", "evt": "READY", "data": map[string]any{}})
		for {
			op, m := f.read()
			if m == nil || op != opFrame {
				return
			}
			reply := map[string]any{"cmd": m["cmd"], "nonce": m["nonce"], "data": map[string]any{}}
			args, _ := m["args"].(map[string]any)
			switch m["cmd"] {
			case "AUTHORIZE":
				reply["data"] = map[string]any{"code": "abc"}
			case "AUTHENTICATE":
				if args["access_token"] != "tok" {
					reply["evt"] = "ERROR"
					reply["data"] = map[string]any{"code": 4009, "message": "bad token"}
				} else {
					reply["data"] = map[string]any{"user": map[string]any{"id": "1"}}
				}
			case "GET_SELECTED_VOICE_CHANNEL":
				reply["data"] = channels["c1"]
			case "GET_CHANNEL":
				reply["data"] = channels[args["channel_id"].(string)]
			case "SUBSCRIBE":
				id, _ := args["channel_id"].(string)
				subscribed <- m["evt"].(string) + ":" + id
			}
			f.send(reply)
			// After subscribing to the second channel, simulate activity there.
			if m["cmd"] == "SUBSCRIBE" && m["evt"] == "SPEAKING_STOP" && args["channel_id"] == "c1" {
				f.send(map[string]any{"cmd": "DISPATCH", "evt": "SPEAKING_START", "data": map[string]any{"user_id": "2"}})
				f.send(map[string]any{"cmd": "DISPATCH", "evt": "VOICE_CHANNEL_SELECT", "data": map[string]any{"channel_id": "c2", "guild_id": "g"}})
			}
			if m["cmd"] == "SUBSCRIBE" && m["evt"] == "SPEAKING_STOP" && args["channel_id"] == "c2" {
				f.send(map[string]any{"cmd": "DISPATCH", "evt": "VOICE_STATE_CREATE", "data": voiceState("3", "Riley")})
			}
		}
	}()

	tokenEndpoint = tokenSrv.URL
	defer func() { tokenEndpoint = discordTokenURL }()
	st := newState()
	go runSession(Config{ClientID: "id", ClientSecret: "shh"}, st, make(chan struct{}))

	waitFor(t, func() bool {
		s := st.Snapshot()
		return s.Channel != nil && s.Channel.ID == "c2" && len(s.Members) == 2 && s.Members[1].Name == "Riley"
	})
	if id := st.Snapshot().SelfID; id != "1" {
		t.Fatalf("self id not set from AUTHENTICATE: %q", id)
	}
	if tok := loadToken(); tok == nil || tok.AccessToken != "tok" {
		t.Fatalf("token not saved: %+v", tok)
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("condition not met in time")
}

func TestStateSpeakingAndRemove(t *testing.T) {
	st := newState()
	st.SetStatus("connected", "")
	var ch rpcChannel
	b, _ := json.Marshal(map[string]any{"id": "c", "name": "x", "voice_states": []any{voiceState("1", "A"), voiceState("2", "B")}})
	json.Unmarshal(b, &ch)
	st.SetChannel(&ch)
	st.SetSpeaking("2", true)
	if s := st.Snapshot(); !s.Members[1].Speaking || s.Members[0].Speaking {
		t.Fatalf("speaking not tracked: %+v", s.Members)
	}
	st.Remove("1")
	if s := st.Snapshot(); len(s.Members) != 1 || s.Members[0].ID != "2" {
		t.Fatalf("remove failed: %+v", s.Members)
	}
}
