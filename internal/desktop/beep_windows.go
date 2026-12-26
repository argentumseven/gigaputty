package desktop

import "golang.org/x/sys/windows"

var messageBeep = windows.NewLazySystemDLL("user32.dll").NewProc("MessageBeep")

// beep plays the sound that the system has for it.
func beep() bool {
	if messageBeep.Find() != nil {
		return false
	}
	ok, _, _ := messageBeep.Call(0)
	return ok != 0
}
