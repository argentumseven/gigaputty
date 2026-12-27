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
	idle   bool
	epoch  uint64
}

var errScreenLocked = errors.New("unlock GigaPuTTY to access saved passwords")

// Use wall time so suspension counts as inactivity. Once expired, input,
// a settings refresh or a clock change cannot dismiss the lock.
func (s *screenLock) expired(now time.Time) bool {
	// Manual lock does not cancel the idle deadline. On expiry emit a
	// new epoch so a minimized or already locked workspace signs out too.
	if !s.idle && s.delay > 0 && (now.Before(s.last) || now.Sub(s.last) >= s.delay) {
		s.locked, s.idle = true, true
		s.epoch++
	}
	return s.locked
}

// Activity is for local user input only, never terminal or API traffic.
func (p *Profile) Activity(at time.Time, minutes int) {
	if p == nil || p.Temporary() {
		return
	}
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

// IdleSignOut applies to desktop instances. Manual locks can retain live
// connections unless the selected security preset requires termination.
func (p *Profile) IdleSignOut() bool {
	if p == nil || p.ring == nil {
		return false
	}
	s := &p.screen
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.expired(time.Now().Round(0)) && s.idle
}

func (p *Profile) LockScreen() {
	if !p.HasPassphrase() {
		return
	}
	s := &p.screen
	s.mu.Lock()
	if !s.locked {
		s.epoch++
	}
	s.locked = true
	s.mu.Unlock()
}

// LockEpoch lets the backend purge transient credentials once per lock.
func (p *Profile) LockEpoch() uint64 {
	if p == nil {
		return 0
	}
	s := &p.screen
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.expired(time.Now().Round(0)) {
		return s.epoch
	}
	return 0
}

// UnlockScreen authenticates against the current key file and the actual
// running profile. Replacing profile.key cannot unlock someone else's tabs.
func (p *Profile) UnlockScreen(pass string) error {
	if !p.HasPassphrase() {
		return ErrSetup
	}
	p.auth.Lock()
	defer p.auth.Unlock()
	_, secret, err := p.verify(pass)
	clear(secret)
	if err != nil {
		return err
	}
	s := &p.screen
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().Round(0)
	s.expired(now)
	if s.idle && p.ring != nil {
		return errors.New("sign in again to open this profile")
	}
	s.last, s.locked, s.idle = now, false, false
	return nil
}
