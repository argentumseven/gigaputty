package app

import (
	"context"
	"crypto/hpke"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/argentumseven/gigaputty/internal/disk"
	"github.com/argentumseven/gigaputty/internal/history"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/textstream"
	"github.com/argentumseven/gigaputty/internal/vault"
)

// Many devices have no history, or forget it when somebody logs out. So the
// commands of a device are remembered here: encrypted, for the pane of that
// terminal and nothing else, and until its tab is closed. Scripts, the local
// interface and the logs have no way to them. When the user wants them between
// sessions too, they are saved as described in history.Saved.

// How long the commands of a session are kept.
const (
	keepSession = "session" // until the tab is closed
	keepSaved   = "saved"   // on disk as well
	keepOff     = "off"
)

// commandKey is where the vault has the key of what is saved.
const commandKey = vault.HistoryKey

var errNoVault = errors.New("there is no vault yet")

type memory struct {
	saved  history.Saved
	mu     sync.Mutex // one at a time, so that nothing is saved while it is purged
	public hpke.PublicKey
	asked  bool // the user was asked to open the vault for it
	scrub  *time.Timer
}

// keeps tells how long the commands of this tab are kept. The caller holds t.mu.
func (t *Tab) keeps() string {
	switch {
	case t.private || t.deleted || t.app.allowed("commandHistory") != nil:
		return keepOff
	case t.term.Commands == keepSaved && (t.session.ID == "" || t.app.allowed("savedPasswords") != nil):
		return keepSession // there is no place for it, or for its key
	}
	return or(t.term.Commands, keepSession)
}

// harvest remembers the commands before their output is gone. It visits after a
// part of the output, and at the end of a connection.
func (t *Tab) harvest(end bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if end {
		t.take(true)
		t.kept.Break()
	} else if t.stream.Mark().Line-t.kept.From() >= 4000 {
		t.take(false)
	}
}

// take reads the output that has not been read yet, all of it or only what the
// device has finished for sure. The caller holds t.mu.
func (t *Tab) take(end bool) {
	if t.keeps() == keepOff {
		return
	}
	base, lines, oldest := t.stream.Lines(t.kept.From())
	t.kept.Take(base, asLines(lines), t.spots, t.stream.Current(), t.cols, oldest, end)
	t.trim(min(oldest, t.kept.From()))
}

func asLines(all []textstream.Line) []history.Line {
	out := make([]history.Line, len(all))
	for i, l := range all {
		out[i] = history.Line(l)
	}
	return out
}

// trim forgets where something was typed in lines that are gone. The caller holds t.mu.
func (t *Tab) trim(oldest int) {
	t.spots = slices.DeleteFunc(t.spots, func(s history.Spot) bool { return s.Line < oldest })
}

// purge destroys what is remembered up to now. The caller holds t.mu.
func (t *Tab) purge() {
	end := t.stream.Mark().Line
	t.kept.Forget(end)
	t.spots = nil
	t.begun, t.answering = "", false
	t.unsaved = ""
}

// save writes the commands of a device that are not on disk yet, when that is
// wanted.
func (t *Tab) save() {
	m := &t.app.memory
	m.mu.Lock()
	defer m.mu.Unlock()
	t.mu.Lock()
	var list []history.Typed
	last, session := 0, t.session.ID
	if t.keeps() == keepSaved {
		list, last = t.kept.Unsaved()
	}
	t.mu.Unlock()
	if len(list) == 0 {
		return
	}
	public, key, err := t.app.commandKeys()
	if err == nil {
		err = m.saved.Add(public, key, session, history.Visit{Tab: t.run, List: list})
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.unsaved = ""
	if err != nil {
		t.unsaved = err.Error()
		return
	}
	t.kept.Saved(last)
}

// commandKeys returns the key that seals, and the one that opens when the vault
// is open. There is no copy of the first one on disk: whoever could replace it
// there could read what is saved from then on. The caller holds a.memory.mu.
func (a *App) commandKeys() (hpke.PublicKey, *history.Key, error) {
	m := &a.memory
	if s := a.vault.Status(); s.Mode == vault.ModeNone || s.Locked {
		if m.public != nil && s.Locked {
			return m.public, nil, nil
		}
		if s.Mode == vault.ModeNone {
			return nil, nil, errNoVault
		}
		return nil, nil, vault.ErrLocked
	}
	text, ok, err := a.vault.Lookup(commandKey)
	if err != nil {
		return nil, nil, err
	}
	if !ok {
		key, err := history.NewKey()
		if err != nil {
			return nil, nil, err
		}
		// Another window can have made one at the same time.
		if text, err = a.vault.SetNew(commandKey, key.String()); err != nil {
			return nil, nil, err
		}
	}
	key, err := history.ParseKey(text)
	if err != nil {
		return nil, nil, errors.New("the key of the command history is damaged")
	}
	m.public = key.Public()
	return m.public, key, nil
}

// readyToSave asks for the vault once when commands are to be saved, because
// without it that is not possible.
func (t *Tab) readyToSave(ctx context.Context) {
	t.mu.Lock()
	wanted := t.keeps() == keepSaved
	t.mu.Unlock()
	if !wanted {
		return
	}
	m := &t.app.memory
	ask := func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		_, _, err := t.app.commandKeys()
		if m.asked || !(errors.Is(err, vault.ErrLocked) || errors.Is(err, errNoVault)) {
			return false
		}
		m.asked = true
		return true
	}()
	if ask && t.app.openVaultFor(ctx, t.ID, forCommands) == nil {
		m.mu.Lock()
		defer m.mu.Unlock()
		t.app.commandKeys()
	}
}

const forCommands = "The commands of this session are kept between sessions, encrypted. The key for them is in the vault."

// SaveCommands saves the commands of a tab now. It asks for the vault.
func (a *App) SaveCommands(tab string) error {
	t, err := a.tab(tab)
	if err != nil {
		return err
	}
	if t.private {
		return errors.New("command history is disabled in a private tab")
	}
	if err := a.openVaultFor(a.ctx, tab, forCommands); err != nil {
		return err
	}
	t.mu.Lock()
	t.take(false)
	t.mu.Unlock()
	t.save()
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.unsaved != "" {
		return errors.New(t.unsaved)
	}
	return nil
}

// saveCommands saves now and then, so that not much is lost in a crash.
func (a *App) saveCommands() {
	every := time.NewTicker(time.Minute)
	defer every.Stop()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-every.C:
			for _, t := range a.allTabs() {
				t.mu.Lock()
				wanted := t.keeps() == keepSaved
				if wanted {
					t.take(false)
				}
				t.mu.Unlock()
				if wanted {
					t.save()
				}
			}
		}
	}
}

func (a *App) allTabs() []*Tab {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Collect(maps.Values(a.tabs))
}

// scrubSoon wipes what purged commands have left in memory. Many tabs can be
// closed at once, so it waits a moment.
func (a *App) scrubSoon() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.memory.scrub == nil {
		a.memory.scrub = time.AfterFunc(2*time.Second, vault.Scrub)
	} else {
		a.memory.scrub.Reset(2 * time.Second)
	}
}

// Commands are what a session was told, the oldest first.
type Commands struct {
	List []history.Typed `json:"list"`
	// Unsaved says why they are not saved, when they should be.
	Unsaved string `json:"unsaved,omitempty"`
}

// Commands returns the commands of a tab. Those of a device are remembered while
// the tab is there. Those of a shell are found in the output that is still in
// memory, because a shell has a history of its own.
func (a *App) Commands(tab string) (Commands, error) {
	t, err := a.tab(tab)
	if err != nil {
		return Commands{}, err
	}
	base, lines, _ := t.stream.Lines(0)
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.keeps() == keepOff {
		return Commands{}, nil
	}
	return Commands{t.kept.All(base, asLines(lines), t.spots, t.stream.Current(), t.cols), t.unsaved}, nil
}

// EarlierCommands are what was saved of a session.
type EarlierCommands struct {
	Visits  []history.Visit `json:"visits"`
	Damaged int             `json:"damaged,omitempty"` // parts that cannot be read
}

// EarlierCommands reads what was saved of earlier sessions of a tab. It asks for
// the vault when that is locked.
func (a *App) EarlierCommands(tab string) (EarlierCommands, error) {
	t, err := a.tab(tab)
	if err != nil {
		return EarlierCommands{}, err
	}
	t.mu.Lock()
	id, keeps := t.session.ID, t.keeps()
	t.mu.Unlock()
	if keeps != keepSaved || !a.memory.saved.Has(id) {
		return EarlierCommands{}, nil
	}
	if err := a.openVaultFor(a.ctx, tab, forCommands); err != nil {
		return EarlierCommands{}, err
	}
	a.memory.mu.Lock()
	defer a.memory.mu.Unlock()
	_, key, err := a.commandKeys()
	if err != nil {
		return EarlierCommands{}, err
	}
	visits, damaged, err := a.memory.saved.Read(key, id)
	visits = slices.DeleteFunc(visits, func(r history.Visit) bool { return r.Tab == t.run })
	return EarlierCommands{visits, damaged}, err
}

// PurgeCommands destroys the commands of a tab, also those that were saved of
// its session. With output, the output in memory goes too, where they can be
// read as well.
func (a *App) PurgeCommands(tab string, output bool) error {
	t, err := a.tab(tab)
	if err != nil {
		return err
	}
	a.memory.mu.Lock()
	defer a.memory.mu.Unlock()
	t.mu.Lock()
	id := t.session.ID
	t.mu.Unlock()
	for _, other := range a.allTabs() {
		other.mu.Lock()
		match := other == t || id != "" && other.session.ID == id
		if match {
			if output {
				other.stream.Purge(history.IsPrompt)
			}
			other.purge()
		}
		other.mu.Unlock()
		if match && output {
			a.shell.Emit("purged", other.ID)
		}
	}
	if id != "" {
		err = a.memory.saved.Delete(id)
	}
	a.scrubSoon()
	return a.changed("commands", err)
}

// PurgeAllCommands destroys the commands of every session, also those on disk
// with their key.
func (a *App) PurgeAllCommands() error {
	a.memory.mu.Lock()
	defer a.memory.mu.Unlock()
	for _, t := range a.allTabs() {
		t.mu.Lock()
		t.purge()
		t.mu.Unlock()
	}
	a.scrubSoon()
	return a.changed("commands", a.dropSaved())
}

// dropSaved deletes what is on disk, and the key if the vault is open. The
// caller holds a.memory.mu.
func (a *App) dropSaved() error {
	a.memory.public = nil
	err := os.RemoveAll(a.memory.saved.Dir)
	if err == nil && a.vault.Has(commandKey) {
		err = a.vault.Delete(commandKey)
	}
	return err
}

// ClearOutput drops the output of a tab from memory, together with the screen.
func (a *App) ClearOutput(tab string) error {
	t, err := a.tab(tab)
	if err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.take(true)
	t.stream.Drop()
	return nil
}

// tidyCommands deletes what was saved of sessions that do not exist any more.
func (a *App) tidyCommands(now time.Time) {
	files, _ := disk.Glob(a.memory.saved.Dir, "*.sealed")
	if len(files) == 0 {
		return
	}
	tree, err := a.store.Sessions()
	if err != nil {
		return
	}
	for _, f := range files {
		id := filepath.Base(f[:len(f)-len(".sealed")])
		i, err := os.Stat(f)
		if err == nil && now.Sub(i.ModTime()) > 24*time.Hour && !slices.ContainsFunc(tree.Sessions, func(s model.Session) bool { return s.ID == id }) {
			os.Remove(f)
		}
	}
}
