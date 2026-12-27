package vault

import (
	"errors"
	"sync"
	"time"
)

// A screen lock blocks interactive use and password access. The profile
// stays open for existing sessions, encrypted logs and background writes.
type screenLock struct {
	mu     sync.Mutex
	last   time.Time
	delay  time.Duration
	locked bool
}

var errScreenLocked = errors.New("unlock GigaPuTTY to access saved passwords")

// Use wall time so suspension counts as inactivity. Once expired, input,
// a settings refresh or a clock change cannot dismiss the lock.
func (s *screenLock) expired(now time.Time) bool {
	if s.delay > 0 && (now.Before(s.last) || now.Sub(s.last) >= s.delay) {
		s.locked = true
	}
	return s.locked
}

// Activity is for local user input only, never terminal or API traffic.
func (p *Profile) Activity(at time.Time, minutes int) {
	s := &p.screen
	s.mu.Lock()
	defer s.mu.Unlock()
	at = at.Round(0)
	if !s.expired(at) {
		s.last, s.delay = at, time.Duration(minutes)*time.Minute
	}
}

// ScreenState checks the deadline even when no frames are being drawn.
func (p *Profile) ScreenState() (locked bool, deadline time.Time) {
	if p == nil {
		return false, time.Time{}
	}
	s := &p.screen
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.expired(time.Now().Round(0)) {
		return true, time.Time{}
	}
	if s.delay > 0 {
		deadline = s.last.Add(s.delay)
	}
	return false, deadline
}

func (p *Profile) ScreenLocked() bool {
	locked, _ := p.ScreenState()
	return locked
}

func (p *Profile) LockScreen() {
	s := &p.screen
	s.mu.Lock()
	s.locked = true
	s.mu.Unlock()
}

// UnlockScreen authenticates against the current key file and the actual
// running profile. Replacing profile.key cannot unlock someone else's tabs.
func (p *Profile) UnlockScreen(pass string) error {
	p.auth.Lock()
	defer p.auth.Unlock()
	_, secret, err := p.verify(pass)
	clear(secret)
	if err != nil {
		return err
	}
	s := &p.screen
	s.mu.Lock()
	s.last, s.locked = time.Now().Round(0), false
	s.mu.Unlock()
	return nil
}
