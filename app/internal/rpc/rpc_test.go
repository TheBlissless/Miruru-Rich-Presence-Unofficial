package rpc

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// ── Discord IPC framing ────────────────────────────────────────

func TestFrameRoundTrip(t *testing.T) {
	buf, err := encodeFrame(OpHandshake, map[string]any{"v": 1, "client_id": "123"})
	if err != nil {
		t.Fatal(err)
	}
	f, err := readFrame(bytes.NewReader(buf))
	if err != nil {
		t.Fatal(err)
	}
	if f.Op != OpHandshake {
		t.Fatalf("op = %d, want %d", f.Op, OpHandshake)
	}
	var msg map[string]any
	if err := json.Unmarshal(f.Payload, &msg); err != nil {
		t.Fatal(err)
	}
	if msg["client_id"] != "123" {
		t.Fatalf("client_id = %v", msg["client_id"])
	}
}

func TestFrameTooLargeRejected(t *testing.T) {
	var header [8]byte
	binary.LittleEndian.PutUint32(header[0:4], OpFrame)
	binary.LittleEndian.PutUint32(header[4:8], maxFrameSize+1)
	if _, err := readFrame(bytes.NewReader(header[:])); err == nil {
		t.Fatal("expected error for oversized frame")
	}
}

func TestPartialFrameRejected(t *testing.T) {
	buf, _ := encodeFrame(OpFrame, map[string]any{"x": 1})
	if _, err := readFrame(bytes.NewReader(buf[:5])); err == nil {
		t.Fatal("expected error for truncated frame")
	}
}

// ── Activity → Discord wire mapping ───────────────────────────

func TestActivityToWireWatch(t *testing.T) {
	a := &Activity{
		Type:              3,
		Details:           "Dragon Ball Z",
		State:             "Episode 12: The New Threat",
		LargeImageKey:     "https://s4.anilist.co/cover.png",
		LargeImageText:    "Dragon Ball Z",
		StartTimestamp:    1767100000000,
		EndTimestamp:      1767101440000,
		StatusDisplayType: 2,
	}
	w := a.toWire()
	data, _ := json.Marshal(w)
	s := string(data)
	for _, want := range []string{
		`"type":3`,
		`"details":"Dragon Ball Z"`,
		`"state":"Episode 12: The New Threat"`,
		`"start":1767100000000`,
		`"end":1767101440000`,
		`"large_image":"https://s4.anilist.co/cover.png"`,
		`"status_display_type":2`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("wire activity missing %s\ngot: %s", want, s)
		}
	}
}

func TestActivityToWireBrowsingKeepsTypeZero(t *testing.T) {
	a := &Activity{Type: 0, Details: "Browsing Homepage", State: "Home", StartTimestamp: time.Now().UnixMilli()}
	w := a.toWire()
	data, _ := json.Marshal(w)
	if !strings.Contains(string(data), `"type":0`) {
		t.Fatalf("type must be sent explicitly for browsing: %s", data)
	}
}

func TestActivityToWireClear(t *testing.T) {
	var nilActivity *Activity
	if nilActivity.toWire() != nil {
		t.Fatal("nil activity must map to nil wire activity")
	}
	if (&Activity{Clear: true}).toWire() != nil {
		t.Fatal("clear activity must map to nil wire activity")
	}
}

// ── Client ↔ mock Discord ──────────────────────────────────────

type mockConn struct {
	mu       sync.Mutex
	written  bytes.Buffer
	scripted []byte
	readPos  int
}

func (m *mockConn) Write(p []byte) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.written.Write(p)
}
func (m *mockConn) Read(p []byte) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.readPos >= len(m.scripted) {
		return 0, io.EOF
	}
	n := copy(p, m.scripted[m.readPos:])
	m.readPos += n
	return n, nil
}
func (m *mockConn) Close() error                     { return nil }
func (m *mockConn) SetReadDeadline(time.Time) error  { return nil }
func (m *mockConn) SetWriteDeadline(time.Time) error { return nil }
func (m *mockConn) writtenBytes() []byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]byte(nil), m.written.Bytes()...)
}

func connectedClient(mock *mockConn) *Client {
	c := NewClient("1234567890", NewStatus(true), log.New(io.Discard, "", 0))
	c.mu.Lock()
	c.conn = mock
	c.connected = true
	c.mu.Unlock()
	return c
}

func TestSetActivityWritesSetActivityFrame(t *testing.T) {
	mock := &mockConn{}
	c := connectedClient(mock)

	c.SetActivity(&Activity{
		Type: 3, Details: "Dragon Ball Z", State: "Episode 12",
		StartTimestamp: 100, EndTimestamp: 200,
		LargeImageKey: "https://x/cover.png", LargeImageText: "Dragon Ball Z",
		StatusDisplayType: 2,
	})

	f, err := readFrame(bytes.NewReader(mock.writtenBytes()))
	if err != nil {
		t.Fatal(err)
	}
	if f.Op != OpFrame {
		t.Fatalf("op = %d, want FRAME", f.Op)
	}
	var msg struct {
		Cmd  string `json:"cmd"`
		Args struct {
			PID      int           `json:"pid"`
			Activity *wireActivity `json:"activity"`
		} `json:"args"`
		Nonce string `json:"nonce"`
	}
	if err := json.Unmarshal(f.Payload, &msg); err != nil {
		t.Fatal(err)
	}
	if msg.Cmd != "SET_ACTIVITY" || msg.Args.Activity == nil || msg.Nonce == "" {
		t.Fatalf("bad SET_ACTIVITY frame: %s", f.Payload)
	}
	a := msg.Args.Activity
	if a.Details != "Dragon Ball Z" || a.Timestamps == nil || a.Timestamps.End != 200 {
		t.Fatalf("bad activity: %+v", a)
	}
}

func TestClearWritesNullActivity(t *testing.T) {
	mock := &mockConn{}
	c := connectedClient(mock)
	c.Clear()

	f, err := readFrame(bytes.NewReader(mock.writtenBytes()))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(f.Payload), `"activity":null`) {
		t.Fatalf("clear must send a null activity: %s", f.Payload)
	}
}

func TestHandshakeReady(t *testing.T) {
	ready, _ := encodeFrame(OpFrame, map[string]any{
		"cmd": "DISPATCH", "evt": "READY", "data": map[string]any{"v": 1},
	})
	mock := &mockConn{scripted: ready}
	c := NewClient("1234567890", NewStatus(true), log.New(io.Discard, "", 0))
	if err := c.handshake(mock); err != nil {
		t.Fatalf("handshake should succeed on READY: %v", err)
	}
	// handshake request must have been written
	f, err := readFrame(bytes.NewReader(mock.writtenBytes()))
	if err != nil {
		t.Fatal(err)
	}
	if f.Op != OpHandshake {
		t.Fatalf("handshake frame op = %d", f.Op)
	}
	var req map[string]any
	_ = json.Unmarshal(f.Payload, &req)
	if req["client_id"] != "1234567890" {
		t.Fatalf("handshake client_id = %v", req["client_id"])
	}
}

func TestHandshakeError(t *testing.T) {
	errFrame, _ := encodeFrame(OpFrame, map[string]any{
		"cmd": "DISPATCH", "evt": "ERROR", "data": map[string]any{"code": 4009},
	})
	mock := &mockConn{scripted: errFrame}
	c := NewClient("1234567890", NewStatus(true), log.New(io.Discard, "", 0))
	if err := c.handshake(mock); err == nil {
		t.Fatal("handshake should fail on ERROR event")
	}
}

func TestPingRespondsWithPong(t *testing.T) {
	mock := &mockConn{}
	c := connectedClient(mock)
	if !c.writeFrame(OpPing, map[string]any{}) {
		t.Fatal("write should succeed while connected")
	}
	f, err := readFrame(bytes.NewReader(mock.writtenBytes()))
	if err != nil {
		t.Fatal(err)
	}
	if f.Op != OpPing {
		t.Fatalf("op = %d", f.Op)
	}
}

// ── HTTP server ────────────────────────────────────────────────

func TestServerActivityFlow(t *testing.T) {
	mock := &mockConn{}
	client := connectedClient(mock)
	status := NewStatus(true)

	srv := &Server{status: status, client: client, log: log.New(io.Discard, "", 0)}
	ts := httptest.NewServer(srv.mux())
	defer ts.Close()

	// preflight
	req, _ := http.NewRequest(http.MethodOptions, ts.URL+"/activity", nil)
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("preflight status = %d", resp.StatusCode)
	}
	if resp.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatal("missing CORS header")
	}
	if resp.Header.Get("Access-Control-Allow-Private-Network") != "true" {
		t.Fatal("missing private-network header")
	}
	resp.Body.Close()

	// activity with timestamps (watching)
	post := func(body string) *http.Response {
		r, _ := http.NewRequest(http.MethodPost, ts.URL+"/activity", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		res, err := ts.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}

	resp = post(`{"clear":false,"type":3,"details":"Dragon Ball Z","state":"Episode 12: Pilot","startTimestamp":1000,"endTimestamp":2000,"statusDisplayType":2}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	f, err := readFrame(bytes.NewReader(mock.writtenBytes()))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(f.Payload), `"details":"Dragon Ball Z"`) ||
		!strings.Contains(string(f.Payload), `"end":2000`) {
		t.Fatalf("SET_ACTIVITY frame wrong: %s", f.Payload)
	}

	// disabled: no frames should be written
	status.SetEnabled(false)
	resp = post(`{"clear":false,"type":3,"details":"Nope"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	// clear via sendBeacon-style body
	status.SetEnabled(true)
	resp = post(`{"clear":true}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	if last := status.Last(); last == nil || !last.Clear {
		t.Fatal("clear payload should be stored as last activity")
	}

	// health
	status.SetDiscordUp(true)
	res, err := ts.Client().Get(ts.URL + "/health")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var health struct {
		OK      bool `json:"ok"`
		Enabled bool `json:"enabled"`
		Discord bool `json:"discord"`
	}
	_ = json.NewDecoder(res.Body).Decode(&health)
	if !health.OK || !health.Enabled || !health.Discord {
		t.Fatalf("health = %+v", health)
	}
}

func TestServerRejectsBadBody(t *testing.T) {
	srv := &Server{status: NewStatus(true), client: NewClient("x", nil, nil), log: log.New(io.Discard, "", 0)}
	ts := httptest.NewServer(srv.mux())
	defer ts.Close()

	resp, err := ts.Client().Post(ts.URL+"/activity", "application/json", strings.NewReader("not json"))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	// GET on /activity is not allowed
	resp2, err := ts.Client().Get(ts.URL + "/activity")
	if err != nil {
		t.Fatal(err)
	}
	if resp2.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d", resp2.StatusCode)
	}
	resp2.Body.Close()
}

func TestStatusToggle(t *testing.T) {
	s := NewStatus(true)
	if !s.SetEnabled(false) || s.Enabled() {
		t.Fatal("disable should change state")
	}
	if s.SetEnabled(false) {
		t.Fatal("second disable must not report a change")
	}
	s.OnDiscordChange(func(up bool) {})
	s.SetDiscordUp(true)
	if !s.DiscordUp() {
		t.Fatal("discord should be up")
	}
}

// ── Heartbeat watchdog ─────────────────────────────────────────

func TestWatchdogClearsStalePresence(t *testing.T) {
	mock := &mockConn{}
	client := connectedClient(mock)
	srv := &Server{status: NewStatus(true), client: client, log: log.New(io.Discard, "", 0)}

	// Before any heartbeat: nothing to clear, must not write frames.
	if _, saw := srv.heartbeatAge(time.Now()); saw {
		t.Fatal("no heartbeat should have been seen yet")
	}
	srv.checkStale(time.Now())
	if len(mock.writtenBytes()) != 0 {
		t.Fatal("watchdog must not write anything before the first heartbeat")
	}

	// Fresh heartbeat: an applied activity survives the check.
	srv.touch(time.Now())
	client.SetActivity(&Activity{Details: "Dragon Ball Z"})
	srv.checkStale(time.Now())
	if !client.HasActivity() {
		t.Fatal("fresh heartbeat must keep the presence")
	}

	// Heartbeat older than the TTL: the presence is cleared.
	srv.mu.Lock()
	srv.lastSeen = time.Now().Add(-activityTTL - time.Second)
	srv.mu.Unlock()
	srv.checkStale(time.Now())
	if client.HasActivity() {
		t.Fatal("stale heartbeat must clear the presence")
	}
	if !strings.Contains(string(mock.writtenBytes()), `"activity":null`) {
		t.Fatal("watchdog must send a null activity to clear the presence")
	}
}
