// Package model holds the types that are stored on disk and shared with the UI.
package model

import (
	"errors"
	"slices"
	"strings"
	"unicode"
)

// Protocols.
const (
	ProtoSSH     = "ssh"
	ProtoSSH1    = "ssh1"
	ProtoTelnet  = "telnet"
	ProtoTelnetS = "telnets"
	ProtoRlogin  = "rlogin"
	ProtoRaw     = "raw"
	ProtoSerial  = "serial"
	ProtoLocal   = "local"
	ProtoKube    = "kube" // a workload of a cluster, through kubectl
	// File transfers without a terminal.
	ProtoSFTP = "sftp"
	ProtoSCP  = "scp"
	ProtoFTP  = "ftp"
	ProtoFTPS = "ftps" // explicit TLS, or implicit on port 990
)

// FilesOnly reports whether a protocol has no terminal.
func FilesOnly(proto string) bool {
	return proto == ProtoSCP || proto == ProtoSFTP || proto == ProtoFTP || proto == ProtoFTPS
}

// UsesSSH reports whether a session uses SSH-2 authentication.
func UsesSSH(proto string) bool {
	return proto == ProtoSSH || proto == ProtoSFTP || proto == ProtoSCP
}

// DefaultPort returns the usual port of a protocol, or 0.
func DefaultPort(proto string) int {
	switch proto {
	case ProtoSSH, ProtoSSH1, ProtoSFTP, ProtoSCP:
		return 22
	case ProtoFTP, ProtoFTPS:
		return 21
	case ProtoTelnet:
		return 23
	case ProtoTelnetS:
		return 992
	case ProtoRlogin:
		return 513
	}
	return 0
}

// Session is a saved connection profile. Zero values inside Terminal,
// Highlight and Logging mean "use the global default".
type Session struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Folder       string   `json:"folder,omitempty"` // slash separated
	Protocol     string   `json:"protocol"`         // see Proto…
	Host         string   `json:"host,omitempty"`
	Port         int      `json:"port,omitempty"`
	Username     string   `json:"username,omitempty"`
	CredentialID string   `json:"credentialId,omitempty"`
	Tags         []string `json:"tags,omitempty"`
	Notes        string   `json:"notes,omitempty"`
	Color        string   `json:"color,omitempty"`
	Production   bool     `json:"production,omitempty"`  // extra confirmation before pasting or broadcasting
	Criticality  int      `json:"criticality,omitempty"` // 1 to 10, 0 = not set

	SSH      SSHOptions      `json:"ssh"`
	Telnet   TelnetOptions   `json:"telnet"`
	Serial   SerialOptions   `json:"serial"`
	Local    LocalOptions    `json:"local"`
	Kube     KubeOptions     `json:"kube,omitzero"`
	Proxy    ProxyOptions    `json:"proxy"`
	Terminal TerminalOptions `json:"terminal"`

	Highlight HighlightOptions `json:"highlight"`
	Logging   LogOptions       `json:"logging"`

	LoginSteps    []LoginStep `json:"loginSteps,omitempty"`
	KeepAlive     KeepAlive   `json:"keepAlive"`
	AutoReconnect bool        `json:"autoReconnect,omitempty"`
	ButtonBar     string      `json:"buttonBar,omitempty"`
	Triggers      []string    `json:"triggers,omitempty"` // trigger IDs, empty = all global ones

	// Source is the connection that a session comes from. Such sessions are
	// not in the session file and follow what the connection finds.
	Source string `json:"source,omitempty"`
}

// HasDevice tells whether there is a device to classify, which includes a
// serial console. A local program has none, unless an inventory has found it:
// then it is the way to a device, as the aws program is to an instance.
func (s *Session) HasDevice() bool { return s.Protocol != ProtoLocal || s.Source != "" }

// NormalizeDeviceLabels drops labels that describe nothing, even when they
// are read from an older profile.
func (s *Session) NormalizeDeviceLabels() {
	if !s.HasDevice() {
		s.Production, s.Criticality = false, 0
	}
}

// CheckPorts refuses numbers that no port has. Zero stands for the usual one.
func (s *Session) CheckPorts() error {
	ports := []int{s.Port, s.Proxy.Port}
	for _, f := range s.SSH.Forwards {
		ports = append(ports, f.BindPort, f.DestPort)
	}
	for _, p := range ports {
		if p < 0 || p > 65535 {
			return errors.New("ports go from 1 to 65535")
		}
	}
	return nil
}

// DropPorts sets such ports back to the usual ones, and removes tunnels that
// have them. It tells whether there were any.
func (s *Session) DropPorts() bool {
	if s.CheckPorts() == nil {
		return false
	}
	for _, p := range []*int{&s.Port, &s.Proxy.Port} {
		if *p < 0 || *p > 65535 {
			*p = 0
		}
	}
	s.SSH.Forwards = slices.DeleteFunc(s.SSH.Forwards, func(f PortForward) bool {
		return min(f.BindPort, f.DestPort) < 0 || max(f.BindPort, f.DestPort) > 65535
	})
	return true
}

// CheckCriticality tells whether a level is one of 1 to 10, or 0 for none.
func CheckCriticality(n int) error {
	if n < 0 || n > 10 {
		return errors.New("the criticality goes from 1 to 10")
	}
	return nil
}

type SSHOptions struct {
	Algorithms    string        `json:"algorithms,omitempty"` // "", modern, standard, legacy, custom
	Custom        AlgorithmSet  `json:"custom"`
	Allow         []string      `json:"allow,omitempty"` // obsolete algorithms accepted for this server
	IdentityFiles []string      `json:"identityFiles,omitempty"`
	Certificates  []string      `json:"certificates,omitempty"` // OpenSSH or X.509 certificates for the keys
	X509          string        `json:"x509,omitempty"`         // "" = the X.509 certificate, then its key alone; only, never
	StoreKey      string        `json:"storeKey,omitempty"`     // SHA-256 of a certificate in the Windows store
	SendCodes     bool          `json:"sendCodes,omitempty"`    // answer with one-time codes without asking
	NoAgent       bool          `json:"noAgent,omitempty"`
	NoPublicKey   bool          `json:"noPublicKey,omitempty"`
	ForwardAgent  bool          `json:"forwardAgent,omitempty"`
	ForwardX11    bool          `json:"forwardX11,omitempty"`
	X11Display    string        `json:"x11Display,omitempty"`
	Jump          []string      `json:"jump,omitempty"` // session IDs or user@host:port, outermost first
	Forwards      []PortForward `json:"forwards,omitempty"`
	Command       string        `json:"command,omitempty"` // run instead of a shell
	NoPTY         bool          `json:"noPty,omitempty"`
	Env           []string      `json:"env,omitempty"` // KEY=value
}

type AlgorithmSet struct {
	KeyExchanges []string `json:"kex,omitempty"`
	Ciphers      []string `json:"ciphers,omitempty"`
	MACs         []string `json:"macs,omitempty"`
	HostKeys     []string `json:"hostKeys,omitempty"`
}

type PortForward struct {
	ID       string `json:"id"`
	Name     string `json:"name,omitempty"`
	Kind     string `json:"kind"` // local, remote, dynamic
	BindHost string `json:"bindHost,omitempty"`
	BindPort int    `json:"bindPort"`
	DestHost string `json:"destHost,omitempty"`
	DestPort int    `json:"destPort,omitempty"`
	Manual   bool   `json:"manual,omitempty"` // do not start on connect
}

type TelnetOptions struct {
	LegacyTLS bool `json:"legacyTls,omitempty"` // telnet over TLS or FTPS, explicit legacy compatibility
	Passive   bool `json:"passive,omitempty"`   // wait for the server to negotiate
	NoTLSAuth bool `json:"noTlsAuth,omitempty"` // telnets: accept any certificate
	BreakIAC  bool `json:"breakIac,omitempty"`
}

type SerialOptions struct {
	Device   string `json:"device,omitempty"`
	Baud     int    `json:"baud,omitempty"`
	DataBits int    `json:"dataBits,omitempty"`
	Parity   string `json:"parity,omitempty"` // none, odd, even, mark, space
	StopBits string `json:"stopBits,omitempty"`
	Flow     string `json:"flow,omitempty"` // none, xonxoff, rtscts, rtscts+xonxoff
	NoDTR    bool   `json:"noDtr,omitempty"`
	NoRTS    bool   `json:"noRts,omitempty"`
}

type LocalOptions struct {
	Command string   `json:"command,omitempty"` // empty = login shell / PowerShell
	Args    []string `json:"args,omitempty"`
	Dir     string   `json:"dir,omitempty"`
}

// DebugImage has a shell for containers that come without one.
const DebugImage = "busybox:stable"

// KubeOptions name something that runs in a cluster, and the kubectl that
// reaches it.
type KubeOptions struct {
	On     string `json:"on,omitempty"`     // SSH session whose computer runs kubectl, wsl, empty = this computer
	Tool   string `json:"tool,omitempty"`   // empty = kubectl. Words are separated by spaces, as in sudo k3s kubectl
	Config string `json:"config,omitempty"` // kubeconfig file, empty = the usual one
	// Context is the cluster in that file, empty = the current one.
	Context   string `json:"context,omitempty"`
	Namespace string `json:"namespace"`
	Workload  string `json:"workload"` // as deployment/web

	Selector string `json:"selector,omitempty"` // of its pods
	Show     string `json:"show,omitempty"`     // empty = a shell, debug = one of another image, logs, crash, port
	Image    string `json:"image,omitempty"`    // for debug
	Port     int    `json:"port,omitempty"`     // of the service, for port
	Bind     int    `json:"bind,omitempty"`     // on this computer, 0 = any that is free
}

// View tells that it is something to read, not a shell.
func (k *KubeOptions) View() bool { return k.Show != "" && k.Show != "debug" }

type ProxyOptions struct {
	Kind     string `json:"kind,omitempty"` // "", socks5, socks4, http, https (http inside of TLS)
	Host     string `json:"host,omitempty"`
	Port     int    `json:"port,omitempty"`
	Username string `json:"username,omitempty"`
}

type TerminalOptions struct {
	Type          string  `json:"type,omitempty"`
	Encoding      string  `json:"encoding,omitempty"`
	Scrollback    int     `json:"scrollback,omitempty"`
	FontFamily    string  `json:"fontFamily,omitempty"`
	FontSize      float64 `json:"fontSize,omitempty"`
	LineHeight    float64 `json:"lineHeight,omitempty"`
	LetterSpacing float64 `json:"letterSpacing,omitempty"`
	Theme         string  `json:"theme,omitempty"`
	CursorStyle   string  `json:"cursorStyle,omitempty"`
	CursorBlink   string  `json:"cursorBlink,omitempty"` // "", on, off
	Backspace     string  `json:"backspace,omitempty"`   // "", del, bs
	EnterSends    string  `json:"enterSends,omitempty"`  // "", cr, lf, crlf
	LocalEcho     string  `json:"localEcho,omitempty"`   // "", auto, on, off
	ImplicitCR    string  `json:"implicitCr,omitempty"`  // treat a bare LF as CR LF
	CharDelayMs   int     `json:"charDelayMs,omitempty"`
	LineDelayMs   int     `json:"lineDelayMs,omitempty"`
	Pace          string  `json:"pace,omitempty"`          // how a longer text is sent: "" as it fits, echo, fixed, fast
	PromptPattern string  `json:"promptPattern,omitempty"` // wait for this regex between pasted lines
	Timestamps    string  `json:"timestamps,omitempty"`    // "", on, off
	Commands      string  `json:"commands,omitempty"`      // how long the commands of a device are kept: "", session, saved, off
}

type HighlightOptions struct {
	Mode string `json:"mode,omitempty"` // "" (auto), auto, sets, off. In the settings off holds for every session
	// Sets are active together, the first one wins. In auto mode they are
	// added below the detected set.
	Sets []RuleSet `json:"sets,omitempty"`
	// Level is the thoroughness of the detected set, 1 to 5. 0 is the default.
	Level int `json:"level,omitempty"`
	// Subjects is what was chosen for single rule sets, for every session that
	// uses them. Only the settings have it.
	Subjects []RuleSet `json:"subjects,omitempty"`
}

// RuleSet is an active highlight set with its thoroughness, 1 to 5. 0 is what
// the settings say about the set.
type RuleSet struct {
	ID    string `json:"id"`
	Level int    `json:"level,omitempty"`
	Off   bool   `json:"off,omitempty"` // listed but not used
	Own   bool   `json:"own,omitempty"` // what a session says about a set, instead of the settings
}

type LogOptions struct {
	Auto       string `json:"auto,omitempty"` // "", on, off
	Path       string `json:"path,omitempty"` // template
	Format     string `json:"format,omitempty"`
	Timestamps string `json:"timestamps,omitempty"`
	Overwrite  string `json:"overwrite,omitempty"`
}

// LoginStep waits for a pattern and then sends a macro.
type LoginStep struct {
	Expect     string `json:"expect"`
	Send       string `json:"send"`
	TimeoutSec int    `json:"timeoutSec,omitempty"`
	Optional   bool   `json:"optional,omitempty"`
}

type KeepAlive struct {
	Seconds int    `json:"seconds,omitempty"`
	Send    string `json:"send,omitempty"` // macro; empty = protocol level no-op
}

// Credential is a reusable login. The secrets live in the vault.
type Credential struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Username     string `json:"username"`
	IdentityFile string `json:"identityFile,omitempty"`
	StoreKey     string `json:"storeKey,omitempty"` // SHA-256 of a certificate in the Windows store, also on a smart card
}

// Button is one macro button.
type Button struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Tooltip string `json:"tooltip,omitempty"`
	Color   string `json:"color,omitempty"`
	Action  string `json:"action"` // insert, send, script, session, request, command: something the program does itself
	Value   string `json:"value"`
	Target  string `json:"target,omitempty"` // "" or broadcast, all, single (refuse while broadcasting)
	Hotkey  string `json:"hotkey,omitempty"`
	Ask     string `json:"ask,omitempty"`     // when to ask first: "" = for several sessions and in production, always, many = for several sessions, never
	Confirm bool   `json:"confirm,omitempty"` // older files: always ask first
}

// ValidInsert restricts literal buttons to one line without terminal keys.
// The terminal receives the text as typed, without macro expansion.
func (b Button) ValidInsert() bool {
	return strings.TrimSpace(b.Value) != "" && strings.IndexFunc(b.Value, func(r rune) bool {
		return unicode.IsControl(r) || unicode.In(r, unicode.Zl, unicode.Zp, unicode.Cf) && r != '\u200c' && r != '\u200d'
	}) < 0
}

type ButtonBar struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Group   string   `json:"group,omitempty"` // of those that come with the program
	Builtin bool     `json:"builtin,omitempty"`
	Buttons []Button `json:"buttons"`
}

// Snippet is a longer reusable command.
type Snippet struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Folder string   `json:"folder,omitempty"`
	Body   string   `json:"body"`
	Tags   []string `json:"tags,omitempty"`
}

// Trigger reacts to a line of output.
type Trigger struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Pattern     string `json:"pattern"`
	MatchCase   bool   `json:"matchCase,omitempty"`
	Action      string `json:"action"` // notify, bell, send, script, mark
	Value       string `json:"value,omitempty"`
	CooldownSec int    `json:"cooldownSec,omitempty"`
	Disabled    bool   `json:"disabled,omitempty"`
}

// Settings are the global options.
type Settings struct {
	Appearance   string            `json:"appearance"` // system, light, dark
	Accent       string            `json:"accent,omitempty"`
	Terminal     TerminalOptions   `json:"terminal"`
	Highlight    HighlightOptions  `json:"highlight"`
	OverANSI     bool              `json:"overAnsi"` // highlight text the server already colored
	Logging      LogOptions        `json:"logging"`
	Algorithms   string            `json:"algorithms"`
	Authorities  AuthorityOptions  `json:"authorities"`
	KeepAlive    KeepAlive         `json:"keepAlive"`
	ConnectSec   int               `json:"connectSec"` // below 0 = until the user stops it
	CopyOnSelect bool              `json:"copyOnSelect"`
	KubeImage    string            `json:"kubeImage,omitempty"` // of the shell beside a container that has none
	RightClick   string            `json:"rightClick"`          // menu, paste (copy selection first), paste-only
	MiddleClick  string            `json:"middleClick"`         // paste, menu, none
	PasteGuard   string            `json:"pasteGuard"`          // multiline, always, production
	PasteEnter   bool              `json:"pasteEnter"`          // append one Enter to terminal pastes
	BellStyle    string            `json:"bellStyle"`           // visual, sound, none
	ConfirmClose bool              `json:"confirmClose"`
	OnEnd        string            `json:"onEnd"` // what a tile does when its session ends: auto, close, stay
	RestoreTabs  bool              `json:"restoreTabs"`
	ScriptDir    string            `json:"scriptDir,omitempty"`
	PythonPath   string            `json:"pythonPath,omitempty"`
	Keymap       map[string]string `json:"keymap,omitempty"` // command -> chord
	WordChars    string            `json:"wordChars"`
	VaultLockMin int               `json:"vaultLockMin"`          // minutes without use, 0 = never
	KeepLogDays  int               `json:"keepLogDays,omitempty"` // session logs older than that are deleted, 0 = never
}

// AuthorityOptions says when an X.509 certificate proves who a server is.
type AuthorityOptions struct {
	System   bool   `json:"system,omitempty"`   // believe the authorities of this computer too
	Lists    string `json:"lists,omitempty"`    // a revocation list, or a folder of them
	NeedList bool   `json:"needList,omitempty"` // only certificates that a current list covers count
}

// ConnectSec is how long a server that does not answer is tried for, in seconds.
const ConnectSec = 60

// DefaultSettings returns the settings of a fresh install.
func DefaultSettings() Settings {
	return Settings{
		Appearance: "dark",
		Terminal: TerminalOptions{
			Type: "xterm-256color", Encoding: "utf-8", Scrollback: 20000,
			FontFamily: "JetBrains Mono", FontSize: 13, LineHeight: 1.15, Theme: "giga-dark",
			CursorStyle: "block", CursorBlink: "on", Backspace: "del", EnterSends: "cr",
			LocalEcho: "auto", ImplicitCR: "off", Timestamps: "off",
		},
		Highlight:    HighlightOptions{Mode: "auto"},
		Logging:      LogOptions{Auto: "off", Path: "%N/%Y-%M-%D_%h%m%s.log", Format: "clean", Timestamps: "off", Overwrite: "off"},
		Algorithms:   "standard",
		KeepAlive:    KeepAlive{Seconds: 60},
		ConnectSec:   ConnectSec,
		RightClick:   "menu",
		MiddleClick:  "paste",
		OnEnd:        "auto",
		PasteGuard:   "multiline",
		BellStyle:    "visual",
		ConfirmClose: true,
		WordChars:    " ()[]{}'\",;|",
		VaultLockMin: 15,
	}
}
