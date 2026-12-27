package app

import (
	"errors"
	"sync"
	"time"

	"github.com/argentumseven/gigaputty/internal/store"
)

// Keep only the latest preview or rollback, never the passphrase.
type exchangeState struct {
	mu      sync.Mutex
	current *store.Exchange
	applied bool
	expiry  *time.Timer
}

func (s *exchangeState) clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.current = nil
	if s.expiry != nil {
		s.expiry.Stop()
	}
}

func (a *App) PreviewExchange(path, pass string, writing, commands bool) (store.Preview, error) {
	if a.security.Strict() {
		return store.Preview{}, errors.New("STIG hardening blocks sharing settings through encrypted sync")
	}
	s := &a.exchange
	s.mu.Lock()
	defer s.mu.Unlock()
	x, err := a.store.PrepareExchange(a.rules, path, pass, writing, commands)
	if err != nil {
		return store.Preview{}, err
	}
	if s.expiry != nil {
		s.expiry.Stop()
	}
	s.current, s.applied = x, false
	s.expiry = time.AfterFunc(10*time.Minute, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.current == x {
			s.current = nil
		}
	})
	return x.Preview, nil
}

// ApplyExchange applies the exact preview once or undoes that application.
func (a *App) ApplyExchange(id string, undo bool) error {
	if a.security.Strict() {
		return errors.New("STIG hardening blocks sharing settings through encrypted sync")
	}
	a.configMu.Lock()
	defer a.configMu.Unlock()
	s := &a.exchange
	s.mu.Lock()
	if s.current == nil || s.current.ID != id || s.applied != undo {
		s.mu.Unlock()
		return errors.New("the preview expired or was replaced. Review the shared file again")
	}
	err := s.current.Apply(undo)
	if err == nil {
		s.applied = true
		if undo {
			s.current = nil
			s.expiry.Stop()
		}
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}
	a.refresh()
	a.changed("rules", nil)
	return a.changed("sessions", nil)
}
