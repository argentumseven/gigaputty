// Old equipment has RSA keys shorter than 1024 bits.
//go:debug rsa1024min=0

// Command gigaputty is the desktop program.
package main

import (
	"context"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	gigaputty "github.com/argentumseven/gigaputty"
	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/store"
	"github.com/argentumseven/gigaputty/internal/vault"
)

// Set by internal/pack. Development builds can still use system libraries.
var bundled string

// window is the desktop window around the application.
type window struct {
	once  sync.Once
	ready chan struct{}
	ctx   context.Context
}

func (w *window) start(ctx context.Context) {
	w.once.Do(func() {
		w.ctx = ctx
		close(w.ready)
	})
}

func (w *window) Emit(event string, data any) {
	<-w.ready
	runtime.EventsEmit(w.ctx, event, data)
}

func (w *window) OpenFiles(title string, multiple bool) ([]string, error) {
	o := runtime.OpenDialogOptions{Title: title, ShowHiddenFiles: true}
	if multiple {
		return runtime.OpenMultipleFilesDialog(w.ctx, o)
	}
	p, err := runtime.OpenFileDialog(w.ctx, o)
	if err != nil || p == "" {
		return nil, err
	}
	return []string{p}, nil
}

func (w *window) OpenDir(title string) (string, error) {
	return runtime.OpenDirectoryDialog(w.ctx, runtime.OpenDialogOptions{Title: title, CanCreateDirectories: true})
}

func (w *window) SaveFile(title, name string) (string, error) {
	return runtime.SaveFileDialog(w.ctx, runtime.SaveDialogOptions{Title: title, DefaultFilename: name, CanCreateDirectories: true})
}

func (w *window) OpenURL(url string)         { runtime.BrowserOpenURL(w.ctx, url) }
func (w *window) Clipboard() (string, error) { return runtime.ClipboardGetText(w.ctx) }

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
	return dir, nil
}

func main() {
	dir := flag.String("dir", "", "configuration directory")
	version := flag.Bool("version", false, "print the version")
	flag.Parse()
	if *version {
		fmt.Println(app.Version)
		return
	}
	vault.Harden()
	if err := run(*dir); err != nil {
		fail(err)
		os.Exit(1)
	}
}

func run(dir string) error {
	dir, err := profile(dir)
	if err != nil {
		return err
	}
	view := app.ViewFolder(dir)
	if err := prepareRuntime(view); err != nil {
		return err
	}
	files, err := fs.Sub(gigaputty.Assets, "frontend/dist")
	if err != nil {
		return err
	}
	w := &window{ready: make(chan struct{})}
	a, err := app.New(w, app.Options{Dir: dir})
	if err != nil {
		return err
	}
	app.WatchCrashes(a)
	frame := app.WindowFrame(a)
	state := options.Normal
	if frame.Maximized {
		state = options.Maximised
	}
	return wails.Run(&options.App{
		Title: "GigaPuTTY", Width: frame.Width, Height: frame.Height, MinWidth: 720, MinHeight: 460, WindowStartState: state,
		AssetServer:      &assetserver.Options{Assets: files},
		BackgroundColour: options.NewRGB(12, 13, 15),
		Bind:             []any{a},
		OnStartup:        w.start,
		OnBeforeClose: func(ctx context.Context) bool {
			if n := app.OpenCount(a); n > 0 {
				text := fmt.Sprintf("%d sessions are connected. Close them and quit?", n)
				if n == 1 {
					text = "One session is connected. Close it and quit?"
				}
				answer, err := runtime.MessageDialog(ctx, runtime.MessageDialogOptions{
					Type: runtime.QuestionDialog, Title: "GigaPuTTY", Message: text, Buttons: []string{"Yes", "No"}, DefaultButton: "No", CancelButton: "No"})
				if err == nil && answer == "No" {
					return true
				}
			}
			f := app.Frame{Maximized: runtime.WindowIsMaximised(ctx)}
			f.Width, f.Height = runtime.WindowGetSize(ctx)
			app.SaveWindowFrame(a, f)
			return false
		},
		OnShutdown:         func(context.Context) { a.Shutdown() },
		SingleInstanceLock: &options.SingleInstanceLock{UniqueId: "gigaputty-" + dir, OnSecondInstanceLaunch: func(options.SecondInstanceData) { <-w.ready; runtime.WindowUnminimise(w.ctx); runtime.Show(w.ctx) }},
		Windows: &windows.Options{WebviewBrowserPath: ownView(), Messages: &windows.Messages{Error: "GigaPuTTY cannot start", ContactAdmin: noView, Webview2NotInstalled: noView, InvalidFixedWebview2: noView,
			WebView2ProcessCrash: "The web view has crashed. Start GigaPuTTY again."}, WebviewUserDataPath: view, IsZoomControlEnabled: false, DisablePinchZoom: true, DLLSearchPaths: windows.DLLSearchSystem32},
		Mac:   &mac.Options{About: &mac.AboutInfo{Title: "GigaPuTTY", Message: "Version " + app.Version}},
		Linux: &linux.Options{ProgramName: "gigaputty"},
	})
}
