package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/argentumseven/gigaputty/internal/capture"
	"github.com/argentumseven/gigaputty/internal/disk"
	"github.com/argentumseven/gigaputty/internal/store"
	"github.com/argentumseven/gigaputty/internal/termlog"
)

// configCommands show the configuration of a device, by highlighting set.
var configCommands = map[string]string{
	"network-generic":   "show running-config",
	"cisco-ios":         "show running-config",
	"cisco-asa":         "show running-config",
	"arista-eos":        "show running-config",
	"aruba-hpe":         "show running-config",
	"ruckus-icx":        "show running-config",
	"dell-sonic":        "show running-configuration",
	"extreme-networks":  "show configuration",
	"juniper-junos":     "show configuration | display set",
	"fortinet-fortios":  "show",
	"paloalto-panos":    "show config running",
	"checkpoint-gaia":   "show configuration",
	"huawei-comware":    "display current-configuration",
	"nokia-sros":        "admin display-config",
	"vyos-frr":          "show configuration commands",
	"f5-bigip":          "show running-config",
	"mikrotik-routeros": "/export",
}

// configIgnore are parts that devices write anew without a change by anybody.
// It is a pattern for both Go and the window.
var configIgnore = strings.Join([]string{
	`^Current configuration : \d+ bytes`, `^!!? ?Last configuration change at .*`, `^! NVRAM config last updated at .*`, `^!Time: .*`, `^!Command: .* at .*`,
	`^(Sun|Mon|Tue|Wed|Thu|Fri|Sat) \w{3} +\d+ \d+:\d+:\d+.*`, `^ntp clock-period .*`, `^: Written by .*`, `^## Last (commit|changed): .*`, `^# .* by RouterOS.*`,
}, "|")

// ConfigPlan is how the configuration of a device is saved.
type ConfigPlan struct {
	Commands string `json:"commands"` // one in each line
	Path     string `json:"path"`
	Exists   string `json:"exists"`         // both: a number is added to the name, replace, add
	Last     string `json:"last,omitempty"` // the file of the last time, if it is still there
}

// ConfigSaved is what came of it.
type ConfigSaved struct {
	Path  string `json:"path"`
	Lines int    `json:"lines"`
	Text  string `json:"text"`
	// The one before, to compare.
	Before     string     `json:"before,omitempty"`
	BeforePath string     `json:"beforePath,omitempty"`
	BeforeAt   *time.Time `json:"beforeAt,omitempty"`
	Ignore     string     `json:"ignore"`
}

const configName = "%N %Y-%M-%D %h%m%s.cfg"

// configFolder is where they go when nobody says otherwise.
func (a *App) configFolder() string {
	return filepath.Join(a.store.Dir, "configurations")
}

func configKey(t *Tab) string {
	if t.session.ID != "" {
		return t.session.ID
	}
	return store.Address(&t.session)
}

// PlanConfig proposes how to save the configuration of the device of a tab.
func (a *App) PlanConfig(tab string) (ConfigPlan, error) {
	t, err := a.tab(tab)
	if err != nil {
		return ConfigPlan{}, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	p := ConfigPlan{Commands: configCommands[t.detected], Exists: "both"}
	dir := a.configFolder()
	last, err := a.store.ConfigFile(configKey(t))
	if err != nil {
		return p, err
	}
	if last != nil {
		p.Commands, dir = last.Commands, filepath.Dir(last.Path)
		if i, err := os.Stat(last.Path); err == nil && i.Mode().IsRegular() {
			p.Last = last.Path
		}
	}
	p.Path = filepath.Join(dir, termlog.Expand(configName, &t.session, time.Now()))
	return p, nil
}

var asksLogin = regexp.MustCompile(`(?i)(?:login|user ?name|password|passcode|passphrase)[^:]{0,40}:\s*$`)

// SaveConfig types commands into an open session and writes what the device
// answers to a file. It uses this session as it is: there is no second
// connection, and no password is read. It returns when that is done.
func (a *App) SaveConfig(tab string, p ConfigPlan) (*ConfigSaved, error) {
	if err := a.requireOpen(); err != nil {
		return nil, err
	}
	if a.security.Strict() {
		return nil, errors.New("configuration capture is disabled by STIG hardening")
	}
	t, err := a.tab(tab)
	if err != nil {
		return nil, err
	}
	if t.info().State != "open" {
		return nil, errNotConnected
	}
	var commands []string
	for _, c := range strings.Split(p.Commands, "\n") {
		if c = strings.TrimSpace(c); c != "" {
			commands = append(commands, c)
		}
	}
	if len(commands) == 0 {
		return nil, errors.New("say which command shows the configuration")
	}
	if !filepath.IsAbs(p.Path) {
		return nil, errors.New("the file needs its whole path")
	}
	if i, err := os.Stat(p.Path); err == nil && !i.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is no file", p.Path)
	}
	var out *ConfigSaved
	j := a.start(a.ctx, t.ID, "config", "Save the configuration", func(ctx context.Context, j *job) error {
		text, err := t.capture(ctx, j, commands)
		if err != nil {
			return err
		}
		out, err = a.writeConfig(t, p, text)
		return err
	})
	<-j.ended
	if j.State != "done" {
		return nil, errors.New(or(j.Error, "stopped, and nothing was saved"))
	}
	return out, nil
}

var errTyped = errors.New("something was typed into the session meanwhile, so nothing was saved")

// capture runs commands in the session as a person would.
func (t *Tab) capture(ctx context.Context, j *job, commands []string) (string, error) {
	if !t.sendMu.TryLock() {
		return "", errors.New("something else is being sent to this session, wait for its end")
	}
	defer t.sendMu.Unlock()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	r := &capture.Terminal{Send: func(text string) error { return t.writeContext(ctx, text) }}
	t.mu.Lock()
	if err := t.free(t.stream.Current()); err != nil {
		t.mu.Unlock()
		return "", err
	}
	t.reader, t.onTyped = r, func() { cancel(errTyped) }
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		t.reader, t.onTyped = nil, nil
		t.mu.Unlock()
	}()
	why := func(err error) error {
		if c := context.Cause(ctx); c != nil {
			if err = c; !errors.Is(err, errTyped) {
				err = ctx.Err()
			}
		}
		r.Leave()
		return err
	}
	prompt, err := r.Prompt(ctx)
	if err != nil {
		return "", why(err)
	}
	if asksLogin.MatchString(prompt) {
		return "", fmt.Errorf("the device is asking for a login: %s", strings.TrimSpace(prompt))
	}
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case <-done:
				return
			case <-time.After(200 * time.Millisecond):
				t.app.progress(j, "", int64(r.Lines()), 0)
			}
		}
	}()
	var parts []string
	for _, c := range commands {
		text, err := r.Run(ctx, prompt, c)
		var no capture.Refused
		if errors.As(err, &no) && no.Silent() && len(commands) > 1 {
			continue // such as a command that only sets something
		}
		if err != nil {
			err = why(err)
			if errors.As(err, &no) && strings.HasSuffix(strings.TrimSpace(prompt), ">") {
				err = fmt.Errorf("%w. The prompt ends with >, so the device may want \"enable\" first", err)
			}
			return "", err
		}
		if len(commands) > 1 {
			text = "----- " + c + " -----\n" + text
		}
		parts = append(parts, text)
	}
	if len(parts) == 0 {
		return "", errors.New("the device answered nothing")
	}
	return strings.Join(parts, "\n"), nil
}

const maxCompare = 16 << 20

func (a *App) writeConfig(t *Tab, p ConfigPlan, text string) (*ConfigSaved, error) {
	t.mu.Lock()
	key := configKey(t)
	t.mu.Unlock()
	out := &ConfigSaved{Lines: strings.Count(text, "\n"), Text: text, Ignore: configIgnore}
	// It is read first, because it may be the file that is replaced now.
	if last, err := a.store.ConfigFile(key); err != nil {
		return nil, err
	} else if last != nil && last.Commands == p.Commands {
		if i, err := os.Stat(last.Path); err == nil && i.Mode().IsRegular() && i.Size() <= maxCompare {
			if data, err := a.store.Profile.ReadSelected(last.Path); err == nil {
				at := i.ModTime()
				out.Before, out.BeforePath, out.BeforeAt = string(data), last.Path, &at
			}
		}
	}
	if err := os.MkdirAll(filepath.Dir(p.Path), 0o700); err != nil {
		return nil, err
	}
	path, err := a.writeNew(p.Path, p.Exists, text)
	if err != nil {
		return nil, err
	}
	out.Path = path
	return out, a.store.SaveConfigFile(store.ConfigFile{ID: key, Commands: p.Commands, Path: path, At: time.Now()})
}

// writeNew writes a file that only this account can read. A file that is there
// is only touched when that was the choice.
func (a *App) writeNew(path, exists, text string) (string, error) {
	if p := a.store.Profile; p != nil {
		data := []byte(text)
		switch exists {
		case "replace":
			return path, p.Write(path, data)
		case "add":
			return path, p.Update(path, func(old []byte) ([]byte, error) { return append(old, data...), nil })
		}
		ext := filepath.Ext(path)
		name := strings.TrimSuffix(path, ext)
		for n := 2; ; n++ {
			err := p.Update(path, func(old []byte) ([]byte, error) {
				if old != nil {
					return nil, os.ErrExist
				}
				return data, nil
			})
			if errors.Is(err, os.ErrExist) && n < 10000 {
				path = fmt.Sprintf("%s (%d)%s", name, n, ext)
				continue
			}
			return path, err
		}
	}
	switch exists {
	case "replace":
		return path, disk.Write(path, []byte(text))
	case "add":
		f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return "", err
		}
		_, err = f.WriteString(text)
		return path, errors.Join(err, f.Close())
	}
	ext := filepath.Ext(path)
	name := strings.TrimSuffix(path, ext)
	for n := 2; ; n++ {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, os.ErrExist) && n < 10000 {
			path = fmt.Sprintf("%s (%d)%s", name, n, ext)
			continue
		} else if err != nil {
			return "", err
		}
		_, err = f.WriteString(text)
		if err = errors.Join(err, f.Close()); err != nil {
			os.Remove(path) // half of a configuration is worse than none
		}
		return path, err
	}
}

// configFiles are those that are still there.
func (a *App) configFiles() []string {
	list, _ := a.store.ConfigFiles()
	var out []string
	for _, c := range list {
		if isFile(c.Path) && !slices.Contains(out, c.Path) {
			out = append(out, c.Path)
		}
	}
	return out
}

// reports are what a terminal answers by itself when a device asks it.
var reports = regexp.MustCompile("\x1b\\[[0-9;?>]*[RcnIOy]|\x1b[]P_][^\x07\x1b]*(?:\x07|\x1b\\\\)")

// begun is what is on the line without Enter after more was typed. Blanks and q
// are left out, because they turn pages.
func begun(line, typed string) string {
	typed = reports.ReplaceAllString(typed, "")
	if i := strings.LastIndexAny(typed, "\r\n\x03\x15"); i >= 0 {
		line, typed = "", typed[i+1:]
	}
	line += strings.Trim(typed, " q")
	for !strings.Contains(line, "\x1b") { // the cursor is still at the end
		i := strings.IndexAny(line, "\x7f\b")
		if i < 0 {
			break
		}
		_, n := utf8.DecodeLastRuneInString(line[:i])
		line = line[:i-n] + line[i+1:]
	}
	return line[max(0, len(line)-1000):]
}
