package rpc

import "sync"

// Status holds the shared runtime state between the HTTP server, the Discord
// client and the tray menu.
type Status struct {
	mu        sync.Mutex
	enabled   bool      // presence enabled (tray checkbox)
	last      *Activity // last activity received from the extension
	discordUp bool      // connected to a Discord IPC pipe
	onDiscord func(up bool)
}

// NewStatus returns a Status with the given enabled default.
func NewStatus(enabled bool) *Status {
	return &Status{enabled: enabled}
}

func (s *Status) Enabled() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.enabled
}

// SetEnabled stores the enabled flag and reports whether it changed.
func (s *Status) SetEnabled(on bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.enabled == on {
		return false
	}
	s.enabled = on
	return true
}

func (s *Status) Last() *Activity {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last
}

func (s *Status) SetLast(a *Activity) {
	s.mu.Lock()
	s.last = a
	s.mu.Unlock()
}

func (s *Status) DiscordUp() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.discordUp
}

// SetDiscordUp stores the Discord connection state and invokes the
// registered change callback (outside the lock) when it changed.
func (s *Status) SetDiscordUp(up bool) {
	s.mu.Lock()
	if s.discordUp == up {
		s.mu.Unlock()
		return
	}
	s.discordUp = up
	cb := s.onDiscord
	s.mu.Unlock()
	if cb != nil {
		cb(up)
	}
}

// OnDiscordChange registers a callback invoked whenever the Discord
// connection state changes. Called from the Discord client goroutine.
func (s *Status) OnDiscordChange(cb func(up bool)) {
	s.mu.Lock()
	s.onDiscord = cb
	s.mu.Unlock()
}
