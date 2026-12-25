package ssh

import "errors"

// Disconnected tells why the other side ended the connection, if err is such an
// end. The text comes from the other side.
func Disconnected(err error) (reason uint32, message string, ok bool) {
	var d *disconnectMsg
	if errors.As(err, &d) {
		return d.Reason, d.Message, true
	}
	return 0, "", false
}

// DisconnectError is the error for a connection that the other side ended.
func DisconnectError(reason uint32, message string) error {
	return &disconnectMsg{Reason: reason, Message: message}
}
