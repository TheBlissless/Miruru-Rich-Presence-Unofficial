package rpc

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"sync"
	"time"
)

const (
	pipeCount        = 10 // \\.\pipe\discord-ipc-0 .. 9
	retryDelay       = 15 * time.Second
	pingPeriod       = 45 * time.Second
	handshakeTimeout = 10 * time.Second
	writeTimeout     = 5 * time.Second
)

// connIO is the connection type used to talk to Discord's named pipe.
type connIO interface {
	io.ReadWriteCloser
	SetReadDeadline(t time.Time) error
	SetWriteDeadline(t time.Time) error
}

// Client is a minimal Discord local RPC client. It keeps trying to connect
// (Discord may not be running yet), re-applies the current activity after
// reconnects, and answers Discord's pings.
type Client struct {
	clientID string
	status   *Status
	log      *log.Logger

	mu        sync.Mutex
	conn      connIO
	connected bool
	activity  *Activity // nil = presence cleared

	writeMu sync.Mutex // serializes frame writes; never held together with mu
}

// NewClient creates a Discord IPC client for the given application ID.
func NewClient(clientID string, status *Status, logger *log.Logger) *Client {
	if logger == nil {
		logger = log.Default()
	}
	return &Client{clientID: clientID, status: status, log: logger}
}

// Run connects to Discord and keeps the connection alive until ctx is done.
// Blocks; run in a goroutine.
func (c *Client) Run(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		c.connectOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(retryDelay):
		}
	}
}

// connectOnce tries pipes 0..9, handshakes the first that opens and pumps
// its messages until the connection drops.
func (c *Client) connectOnce(ctx context.Context) {
	for i := 0; i < pipeCount; i++ {
		if ctx.Err() != nil {
			return
		}
		conn, err := dialPipe(i)
		if err != nil {
			continue
		}
		if err := c.handshake(conn); err != nil {
			c.log.Printf("discord: pipe %d handshake failed: %v", i, err)
			conn.Close()
			continue
		}
		c.log.Printf("discord: connected via pipe %d", i)
		c.setConn(conn)
		c.readLoop(ctx, conn) // blocks until disconnect
		return
	}
	c.log.Printf("discord: not running, retrying in %s", retryDelay)
}

// handshake sends {v:1, client_id} and waits for the DISPATCH READY frame.
func (c *Client) handshake(conn connIO) error {
	buf, err := encodeFrame(OpHandshake, map[string]any{"v": 1, "client_id": c.clientID})
	if err != nil {
		return err
	}
	if _, err := conn.Write(buf); err != nil {
		return err
	}

	deadline := time.Now().Add(handshakeTimeout)
	for time.Now().Before(deadline) {
		_ = conn.SetReadDeadline(time.Now().Add(handshakeTimeout))
		f, err := readFrame(conn)
		_ = conn.SetReadDeadline(time.Time{})
		if err != nil {
			return err
		}
		var msg struct {
			Evt string `json:"evt"`
			Cmd string `json:"cmd"`
		}
		if json.Unmarshal(f.Payload, &msg) == nil {
			if msg.Evt == "READY" {
				return nil
			}
			if msg.Evt == "ERROR" || msg.Cmd == "ERROR" {
				return fmt.Errorf("discord: handshake rejected")
			}
		}
	}
	return fmt.Errorf("discord: handshake timeout")
}

func (c *Client) setConn(conn connIO) {
	c.mu.Lock()
	c.conn = conn
	c.connected = true
	activity := c.activity
	c.mu.Unlock()
	c.status.SetDiscordUp(true)
	if activity != nil {
		c.SetActivity(activity) // re-apply after reconnect
	}
}

func (c *Client) dropConn() {
	c.mu.Lock()
	conn := c.conn
	c.conn = nil
	c.connected = false
	c.mu.Unlock()
	if conn != nil {
		conn.Close()
	}
	c.status.SetDiscordUp(false)
}

// readLoop answers pings and detects dropped connections. Blocks.
func (c *Client) readLoop(ctx context.Context, conn connIO) {
	// This ping goroutine belongs to THIS connection: it must die with it,
	// never write to a newer connection that replaced it.
	go func() {
		ticker := time.NewTicker(pingPeriod)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if !c.writeFrameConn(conn, OpPing, map[string]any{}) {
					return
				}
			}
		}
	}()

	for {
		f, err := readFrame(conn)
		if err != nil {
			c.log.Printf("discord: connection lost (%v)", err)
			c.dropConn()
			return
		}
		switch f.Op {
		case OpPing:
			if !c.writeFrameConn(conn, OpPong, map[string]any{}) {
				return
			}
		case OpClose, OpPong:
			// nothing to do
		case OpFrame:
			// Responses to our SET_ACTIVITY commands. Both outcomes are
			// logged, so "no presence" is diagnosable from log.txt: no
			// response line means the frame never left the app, a
			// "rejected" line means Discord refused it.
			var msg struct {
				Cmd   string `json:"cmd"`
				Evt   string `json:"evt"`
				Nonce string `json:"nonce"`
				Data  struct {
					Code    int    `json:"code"`
					Message string `json:"message"`
				} `json:"data"`
			}
			if err := json.Unmarshal(f.Payload, &msg); err == nil {
				switch {
				case msg.Evt == "ERROR" || msg.Data.Code != 0:
					c.log.Printf("discord: response ERROR (cmd=%s code=%d): %s",
						msg.Cmd, msg.Data.Code, msg.Data.Message)
				case msg.Cmd == "SET_ACTIVITY":
					c.log.Printf("discord: SET_ACTIVITY accepted (nonce=%s)", msg.Nonce)
				}
			}
		}
	}
}

// writeFrame serializes and writes one frame to the current connection.
// Reports false when the client is not connected (frames are re-applied on
// reconnect instead).
func (c *Client) writeFrame(op uint32, payload any) bool {
	c.mu.Lock()
	conn := c.conn
	c.mu.Unlock()
	return c.writeFrameConn(conn, op, payload)
}

// writeFrameConn writes one frame to a specific connection and reports
// false when that connection is no longer the current one — a ping goroutine
// or pong reply from a dead connection must not fire into a newer one.
//
// The client lock is never held while touching the pipe: a wedged pipe can
// block at most this writer for writeTimeout — never the tray, the HTTP
// server or any later SetActivity. Frames are serialized by writeMu so they
// cannot interleave mid-frame.
func (c *Client) writeFrameConn(conn connIO, op uint32, payload any) bool {
	if conn == nil {
		return false
	}
	c.mu.Lock()
	current := c.connected && c.conn == conn
	c.mu.Unlock()
	if !current {
		return false
	}
	buf, err := encodeFrame(op, payload)
	if err != nil {
		return false
	}
	c.writeMu.Lock()
	_ = conn.SetWriteDeadline(time.Now().Add(writeTimeout))
	_, werr := conn.Write(buf)
	_ = conn.SetWriteDeadline(time.Time{})
	c.writeMu.Unlock()
	if werr != nil {
		c.log.Printf("discord: write failed: %v", werr)
		// Writes to a local pipe essentially never fail transiently; treat a
		// failure as a dead connection and let the reconnect cycle re-apply
		// the activity.
		go c.dropConnFor(conn)
		return false
	}
	return true
}

// dropConnFor drops the connection, but only if it is still the current
// one — by the time this runs a reconnect may already have replaced it.
func (c *Client) dropConnFor(conn connIO) {
	c.mu.Lock()
	current := c.conn == conn
	c.mu.Unlock()
	if current {
		c.dropConn()
	}
}

// SetActivity stores the activity and pushes it to Discord when connected.
// A nil or clear activity clears the presence.
func (c *Client) SetActivity(a *Activity) {
	c.mu.Lock()
	c.activity = a
	c.mu.Unlock()
	c.pushCurrent()
}

// Clear removes the presence.
func (c *Client) Clear() {
	c.SetActivity(nil)
}

// HasActivity reports whether an activity is currently applied (and is
// re-applied automatically after a Discord reconnect).
func (c *Client) HasActivity() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.activity != nil && !c.activity.Clear
}

func (c *Client) pushCurrent() {
	c.mu.Lock()
	a := c.activity
	connected := c.connected
	c.mu.Unlock()
	if !connected {
		c.log.Printf("discord: not connected yet — activity stored, re-applied on reconnect")
		return
	}
	if a == nil || a.Clear {
		c.log.Printf("discord: clearing presence")
	} else {
		c.log.Printf("discord: pushing activity details=%q state=%q", a.Details, a.State)
	}
	c.writeFrame(OpFrame, map[string]any{
		"cmd":   "SET_ACTIVITY",
		"args":  map[string]any{"pid": pid(), "activity": a.toWire()},
		"nonce": newNonce(),
	})
}

func newNonce() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}
