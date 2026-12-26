package desktop

import (
	"errors"
	"strings"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
)

// The terminal remains connected while a user chooses how to transfer.
// Opening the menu itself must not attempt another SSH channel.
func (u *UI) transfer(t *tab, problem error) {
	d := u.menu("Files and transfers  ·  " + t.title())
	valid := u.guard(t)
	if t.info.Session.Protocol == model.ProtoSSH {
		limited := errors.Is(problem, app.ErrFileChannelLimit)
		unavailable := errors.Is(problem, app.ErrNoSFTP)
		if limited {
			d.problem = "The device refused another SSH channel. Try a separate SFTP tab to keep this terminal open."
		} else if unavailable {
			d.problem = "The device declined SFTP. You can still use SCP if the device supports it."
		} else if problem != nil {
			d.problem = problem.Error()
		}
		if !limited && !unavailable {
			d.item("folder", "Browse over SFTP", "Use the current SSH connection", func() {
				if valid() {
					u.finish(d)
					u.files(t, "")
				}
			})
		}
		if !unavailable {
			d.item("add", "Open separate SFTP tab", "Start a new SSH connection for files only", func() {
				if !valid() {
					return
				}
				s := t.info.Session
				s.Protocol, s.Name = model.ProtoSFTP, t.title()+" · SFTP"
				// Preserve transport settings and host verification, without
				// replaying shell actions or duplicating port forwards.
				s.LoginSteps, s.SSH.Forwards, s.SSH.Env = nil, nil, nil
				s.SSH.Command, s.SSH.ForwardX11, s.SSH.ForwardAgent = "", false, false
				s.AutoReconnect, s.Logging.Auto = false, "off"
				info, err := u.a.ConnectOnce(s, app.Passwords{}, t.info.Private)
				if err != nil {
					d.problem = err.Error()
					return
				}
				u.finish(d)
				u.add(info)
			})
		}
		// SCP also needs a second session channel on the same connection.
		if !limited {
			u.scpChoices(d, t)
		}
	}
	if u.showTool("servers") {
		d.item("server", "File servers on this computer", "Transfer from the device using SCP, SFTP, FTP or TFTP", u.servers)
		for _, send := range []bool{true, false} {
			d.item(firstIf(send, "upload", "download"), firstIf(send, "TFTP upload", "TFTP download"), "Unencrypted · trusted networks only", func() {
				u.finish(d)
				u.tftp(send)
			})
		}
	}
	d.item("shell", "Transfer through the terminal", "XMODEM, YMODEM or ZMODEM", func() {
		if !valid() {
			return
		}
		u.finish(d)
		u.terminalTransfers(t)
	})
}

func (u *UI) scpChoices(d *dialog, t *tab) {
	id, valid := t.info.ID, u.guard(t)
	for _, up := range []bool{true, false} {
		d.item(firstIf(up, "upload", "download"), firstIf(up, "SCP upload", "SCP download"), "Use a channel on the current SSH connection", func() {
			u.finish(d)
			p := u.show("Secure copy")
			remote := p.edit("Remote path", "", "")
			p.ok("Choose local file", func() error {
				path := remote.value()
				if path == "" {
					return errors.New("Enter the remote path")
				}
				u.picker("Local file", "", false, false, !up, func(paths []string) {
					if len(paths) == 0 || !valid() {
						return
					}
					from, to := path, paths[0]
					if up {
						from, to = to, from
					}
					u.confirm("Copy file?", from+"\n→ "+to, "Copy", func() {
						if !valid() {
							return
						}
						u.task(func() error {
							if up {
								return u.a.ScpUpload(id, from, to)
							}
							return u.a.ScpDownload(id, from, to)
						})
					})
				})
				return nil
			})
		})
	}
}

func (u *UI) terminalTransfers(t *tab) {
	d := u.menu("Transfer through the terminal")
	id, valid := t.info.ID, u.guard(t)
	for _, send := range []bool{true, false} {
		for _, protocol := range []string{"xmodem", "xmodem-1k", "ymodem", "zmodem"} {
			if !send && protocol == "xmodem-1k" {
				continue
			}
			d.item(firstIf(send, "upload", "download"), firstIf(send, "Send", "Receive")+" · "+strings.ToUpper(protocol), t.title(), func() {
				u.finish(d)
				files := !strings.HasPrefix(protocol, "xmodem")
				u.picker("Choose transfer location", "", !send && files, send && files, !send && !files, func(paths []string) {
					if len(paths) == 0 || !valid() {
						return
					}
					u.task(func() error {
						if send {
							return u.a.SendFiles(id, protocol, paths)
						}
						return u.a.ReceiveFiles(id, protocol, paths[0])
					})
				})
			})
		}
	}
}

func (u *UI) tftp(send bool) {
	d := u.show(firstIf(send, "Upload over TFTP", "Download over TFTP"))
	d.note("TFTP sends files without authentication or encryption. Use only on a trusted network.")
	server := d.edit("Server", "", "")
	file := d.edit("Remote file", "", "")
	d.ok("Choose local file", func() error {
		host, p := server.value(), file.value()
		if host == "" || p == "" {
			return errors.New("Enter a server and remote file")
		}
		u.picker("Local file", "", false, false, !send, func(paths []string) {
			if len(paths) > 0 {
				u.task(func() error {
					if send {
						return u.a.TFTPPut(host, paths[0], p)
					}
					return u.a.TFTPGet(host, p, paths[0])
				})
			}
		})
		return nil
	})
}
