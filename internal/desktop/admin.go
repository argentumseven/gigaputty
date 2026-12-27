package desktop

import (
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/transport"
)

// Only a deliberate interactive action opens an administrator shell.
// Never run a saved session, startup script or imported arguments as admin.
func (u *UI) adminShell(side string) {
	if len(u.state.Shells) == 0 || u.profileKey.ScreenLocked() {
		return
	}
	s, detail, err := transport.AdminShell()
	if err != nil {
		u.info("Administrator shell unavailable", sentence(err.Error()))
		return
	}
	d := u.confirmDanger("Open an administrator shell?", detail+"\n\nUse only a trusted computer and profile. Anything sent to this shell can change the system. This private tab skips GigaPuTTY history, logging and restoration. The system shell may still save history.", "Open private tab", func() {
		u.launchAt(model.Session{Name: s.Name, Protocol: model.ProtoLocal, Local: model.LocalOptions{Command: s.Command, Args: s.Args}}, true, side)
	})
	d.safe = true
	d.click = "Choose Open private tab to continue."
}
