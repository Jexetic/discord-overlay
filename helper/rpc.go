package main

// Minimal client for Discord's local RPC over IPC (named pipe on Windows,
// unix socket elsewhere). Frames are: uint32 LE opcode, uint32 LE length, JSON.

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
)

const (
	opHandshake = 0
	opFrame     = 1
	opClose     = 2
	opPing      = 3
	opPong      = 4
)

type rpcMessage struct {
	Cmd   string          `json:"cmd"`
	Evt   string          `json:"evt,omitempty"`
	Nonce string          `json:"nonce,omitempty"`
	Args  any             `json:"args,omitempty"`
	Data  json.RawMessage `json:"data,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return fmt.Sprintf("discord rpc error %d: %s", e.Code, e.Message) }

type RPC struct {
	conn    net.Conn
	writeMu sync.Mutex

	pendingMu sync.Mutex
	pending   map[string]chan *rpcMessage

	Events chan *rpcMessage // DISPATCH messages (except READY, which Handshake consumes)
	done   chan struct{}
	err    error
}

func newRPC(conn net.Conn) *RPC {
	return &RPC{
		conn:    conn,
		pending: map[string]chan *rpcMessage{},
		Events:  make(chan *rpcMessage, 256),
		done:    make(chan struct{}),
	}
}

func (r *RPC) Done() <-chan struct{} { return r.done }
func (r *RPC) Err() error            { return r.err }
func (r *RPC) Close() error          { return r.conn.Close() }

func (r *RPC) writeFrame(op uint32, payload []byte) error {
	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	hdr := make([]byte, 8)
	binary.LittleEndian.PutUint32(hdr[0:4], op)
	binary.LittleEndian.PutUint32(hdr[4:8], uint32(len(payload)))
	if _, err := r.conn.Write(append(hdr, payload...)); err != nil {
		return err
	}
	return nil
}

func (r *RPC) readFrame() (uint32, []byte, error) {
	hdr := make([]byte, 8)
	if _, err := io.ReadFull(r.conn, hdr); err != nil {
		return 0, nil, err
	}
	op := binary.LittleEndian.Uint32(hdr[0:4])
	n := binary.LittleEndian.Uint32(hdr[4:8])
	if n > 16<<20 {
		return 0, nil, fmt.Errorf("frame too large: %d", n)
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r.conn, buf); err != nil {
		return 0, nil, err
	}
	return op, buf, nil
}

// Handshake sends the client id and waits for the READY dispatch.
func (r *RPC) Handshake(clientID string) error {
	payload, _ := json.Marshal(map[string]any{"v": 1, "client_id": clientID})
	if err := r.writeFrame(opHandshake, payload); err != nil {
		return err
	}
	op, data, err := r.readFrame()
	if err != nil {
		return err
	}
	if op == opClose {
		return fmt.Errorf("discord closed the connection during handshake: %s", data)
	}
	var msg rpcMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		return err
	}
	if msg.Cmd != "DISPATCH" || msg.Evt != "READY" {
		return fmt.Errorf("unexpected handshake reply: %s", data)
	}
	go r.readLoop()
	return nil
}

func (r *RPC) readLoop() {
	defer func() {
		r.pendingMu.Lock()
		for k, ch := range r.pending {
			close(ch)
			delete(r.pending, k)
		}
		r.pendingMu.Unlock()
		close(r.done)
	}()
	for {
		op, data, err := r.readFrame()
		if err != nil {
			r.err = err
			return
		}
		switch op {
		case opPing:
			_ = r.writeFrame(opPong, data)
			continue
		case opClose:
			r.err = fmt.Errorf("discord closed the connection: %s", data)
			return
		case opFrame:
		default:
			continue
		}
		var msg rpcMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		if msg.Cmd == "DISPATCH" {
			select {
			case r.Events <- &msg:
			default: // drop if the consumer is badly behind
			}
			continue
		}
		if msg.Nonce != "" {
			r.pendingMu.Lock()
			ch, ok := r.pending[msg.Nonce]
			delete(r.pending, msg.Nonce)
			r.pendingMu.Unlock()
			if ok {
				ch <- &msg
			}
		}
	}
}

func nonce() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Request sends a command and waits for its response. It returns the response's
// data, or an error if Discord answered with evt=ERROR or the connection dropped.
func (r *RPC) Request(cmd string, args any, evt string) (json.RawMessage, error) {
	n := nonce()
	ch := make(chan *rpcMessage, 1)
	r.pendingMu.Lock()
	r.pending[n] = ch
	r.pendingMu.Unlock()

	payload, err := json.Marshal(rpcMessage{Cmd: cmd, Evt: evt, Nonce: n, Args: args})
	if err != nil {
		return nil, err
	}
	if err := r.writeFrame(opFrame, payload); err != nil {
		return nil, err
	}
	select {
	case msg, ok := <-ch:
		if !ok || msg == nil {
			return nil, errors.New("connection to Discord closed")
		}
		if msg.Evt == "ERROR" {
			var e rpcError
			_ = json.Unmarshal(msg.Data, &e)
			return nil, &e
		}
		return msg.Data, nil
	case <-r.done:
		return nil, errors.New("connection to Discord closed")
	}
}

func (r *RPC) Subscribe(evt string, args any) error {
	_, err := r.Request("SUBSCRIBE", args, evt)
	return err
}

func (r *RPC) Unsubscribe(evt string, args any) error {
	_, err := r.Request("UNSUBSCRIBE", args, evt)
	return err
}
