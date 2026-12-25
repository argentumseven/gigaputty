# webview2

`github.com/wailsapp/go-webview2` v1.0.22 (MIT, see `LICENSE`), which `go.mod`
puts in the place of the original. It starts the web view of Windows for Wails.

A web view is a whole browser. By itself it looks for updates of its parts, for
lists of bad websites and for a proxy, and Wails has no option against that.
This program must contact nothing but what its user connects to, so the copy
lets it pass more switches. They are in `cmd/gigaputty/view_windows.go`, and
`test/window/measure.ps1` watches the connections of the real program.

| File | Change |
| --- | --- |
| `pkg/edge/args_ext.go` | new: `ExtraBrowserArgs` |
| `pkg/edge/chromium.go` | one line, marked `// GP`, that uses them |
| `webviewloader/native_module*.go`, `pkg/edge/create_env_native.go` and the DLLs | left out, nothing here uses them |
| `pkg/webview2`, tests | left out, nothing here uses them |
