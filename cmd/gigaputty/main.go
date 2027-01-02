// Old equipment has RSA keys shorter than 1024 bits.
//go:debug rsa1024min=0

// Command gigaputty is the desktop program.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"

	"gioui.org/app"
	"gioui.org/io/event"
	"gioui.org/io/system"
	"gioui.org/op"
	"gioui.org/unit"

	backend "github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/desktop"
	"github.com/argentumseven/gigaputty/internal/filedrop"
	"github.com/argentumseven/gigaputty/internal/store"
	"github.com/argentumseven/gigaputty/internal/transport"
	"github.com/argentumseven/gigaputty/internal/vault"
)

// Resolve relative overrides before any platform-specific setup.
func profile(dir string) (string, error) {
	var err error
	if dir == "" {
		dir, err = store.DefaultDir()
	} else {
		dir, err = filepath.Abs(dir)
	}
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(dir, 0o700); err == nil {
		var probe *os.File
		if probe, err = os.CreateTemp(dir, ".write-test-*"); err == nil {
			err = probe.Close()
			if removeErr := os.Remove(probe.Name()); err == nil {
				err = removeErr
			}
		}
	}
	if err != nil {
		return "", fmt.Errorf("cannot write the portable profile in %s. Unpack the whole folder in a writable location or set GIGAPUTTY_HOME. %w", dir, err)
	}
	return filepath.EvalSymlinks(dir)
}

func main() {
	dir := flag.String("dir", "", "configuration directory")
	setup := flag.Bool("profile-setup", false, "show profile setup and reset before opening the workspace")
	version := flag.Bool("version", false, "print the version")
	flag.Parse()
	if *version {
		fmt.Println(backend.Version)
		return
	}
	vault.Harden()
	transport.HearSignals()
	go func() {
		if err := run(*dir, *setup); err != nil {
			fail(err)
			os.Exit(1)
		}
		os.Exit(0)
	}()
	app.Main()
}

func run(dir string, setup bool) error {
	dir, err := profile(dir)
	if err != nil {
		return err
	}
	// Names without a folder mean the home folder, not wherever the program was
	// started. That place can then also be moved or unplugged meanwhile.
	if home, err := os.UserHomeDir(); err == nil {
		os.Chdir(home)
	}
	release, err := lockProfile(dir)
	if err != nil {
		return fmt.Errorf("cannot open profile %s exclusively. Close its other window first. %w", dir, err)
	}
	defer release()
	cache := backend.CacheFolder(dir)
	driverCache(cache)
	var selected, why string
	for first := true; ; first = false {
		again, force, err := runProfile(dir, cache, setup, first && !setup, &selected, &why)
		if err != nil || !again {
			return err
		}
		setup = force
	}
}

func runProfile(dir, cache string, setup, first bool, selected, why *string) (bool, bool, error) {
	var current atomic.Pointer[app.Window]
	ui := desktop.New(func() {
		if w := current.Load(); w != nil {
			w.Invalidate()
		}
	}, cache)
	defer ui.Hold()()
	ui.Greet(*why)
	prepare := func() error { return ui.PrepareUsers(dir, *selected, setup) }
	if first {
		prepare = func() error { return ui.OpenAtStart(dir) }
	}
	if err := prepare(); err != nil {
		return false, false, err
	}
	var a *backend.App
	defer func() {
		ui.Stop()
		if a != nil {
			a.Shutdown()
		}
		p := ui.ProfileKey()
		p.Close()
		if p.Temporary() {
			_ = os.RemoveAll(p.Directory())
		}
	}()
	size := backend.Frame{Width: 960, Height: 720}
	start := func() error {
		var err error
		p := ui.ProfileKey()
		if p == nil {
			return fmt.Errorf("profile encryption was not initialized")
		}
		*selected = p.Directory()
		a, err = backend.New(ui, backend.Options{Dir: p.Directory(), Profile: p})
		if err != nil {
			return err
		}
		backend.WatchCrashes(a)
		ui.Attach(a)
		size = backend.WindowFrame(a)
		return nil
	}
	if !ui.ProfilePending() {
		// Without the sign-in window nobody could choose another profile.
		if err := start(); err != nil {
			*why = "This profile could not be opened by itself. " + err.Error()
			return true, false, nil
		}
	}
	var inFront atomic.Bool
	var shown atomic.Pointer[app.ViewEvent]
	ui.Attention = func() {
		if v := shown.Load(); v != nil && !inFront.Load() {
			go attention(*v)
		}
	}
	for {
		w := new(app.Window)
		current.Store(w)
		w.Option(app.Title("GigaPuTTY"), app.Size(unit.Dp(size.Width), unit.Dp(size.Height)), app.MinSize(720, 460))
		if size.Maximized {
			w.Option(app.Maximized.Option())
		}
		var view app.ViewEvent
		var detach func()
		var target *filedrop.Target
		clearDrops := func(closing bool) {
			if detach == nil {
				return
			}
			ui.FileDrops(nil)
			target.Closing = closing
			w.Run(detach)
			detach, target = nil, nil
		}
		var last desktop.Caption
		syncCaption := func() {
			theme := ui.Caption()
			if view != nil && view.Valid() && theme != last {
				w.Run(func() { applyCaption(view, theme) })
				last = theme
			}
		}
		var ops op.Ops
		closing := false
	window:
		for {
			var next event.Event
			ui.Idle(func() { next = w.Event() })
			switch e := next.(type) {
			case app.ViewEvent:
				// Native registrations belong to this view and its event thread.
				clearDrops(false)
				if e.Valid() {
					target = &filedrop.Target{Wake: w.Invalidate}
					w.Run(func() { detach = attachDrops(e, target) })
					if detach != nil {
						ui.FileDrops(target)
					}
				}
				view, last = e, desktop.Caption{}
				shown.Store(&e)
				syncCaption()
			case app.ConfigEvent:
				size.Maximized = e.Config.Mode == app.Maximized
				inFront.Store(e.Config.Focused)
			case *app.ClosingEvent:
				// The window stays while it asks. It can be closed from the bar of
				// the system while it is minimized, and nobody would see the question.
				if !closing && !ui.CanClose() {
					e.Abort()
					ui.AskQuit()
					w.Perform(system.ActionRaise)
				} else {
					clearDrops(true)
				}
			case app.FrameEvent:
				if target != nil && target.Frame != nil {
					target.Frame()
				}
				gtx := app.NewContext(&ops, e)
				if !size.Maximized && e.Size.X > 0 && e.Size.Y > 0 {
					size.Width = int(e.Metric.PxToDp(e.Size.X))
					size.Height = int(e.Metric.PxToDp(e.Size.Y))
				}
				ui.Layout(gtx)
				e.Frame(gtx.Ops)
				if a == nil && !ui.ProfilePending() && !ui.Quitting() {
					if err := start(); err != nil {
						return false, false, err
					}
					w.Option(app.Size(unit.Dp(size.Width), unit.Dp(size.Height)))
					if size.Maximized {
						w.Option(app.Maximized.Option())
					}
					w.Invalidate()
				}
				syncCaption()
				if ui.Quitting() && !closing {
					closing = true
					w.Perform(system.ActionClose)
				}
			case app.DestroyEvent:
				clearDrops(false)
				current.Store(nil)
				shown.Store(nil)
				if e.Err != nil {
					return false, false, e.Err
				}
				break window
			}
		}
		// A window that is taken away without being asked does not end what is
		// open. Another one takes its place, with the question.
		if closing || ui.CanClose() {
			if a != nil && !ui.ProfileKey().ScreenLocked() {
				backend.SaveWindowFrame(a, size)
			}
			*why = ui.SignedOut()
			return ui.RestartForProfile() || ui.RestartForSecurity(), ui.RestartForProfile(), nil
		}
		ui.AskQuit()
	}
}
