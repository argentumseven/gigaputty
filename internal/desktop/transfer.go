package desktop

import (
	"errors"
	"strings"

	"github.com/argentumseven/gigaputty/internal/model"
)

func (u *UI) transfer(t *tab) {
	d := u.menu("Transfer files")
	id, valid := t.info.ID, u.guard(t)
	if t.info.Session.Protocol == "ssh" || model.FilesOnly(t.info.Session.Protocol) {
		d.item("folder", "Browse files", "", func() {
			u.finish(d)
			if valid() {
				u.files(t, "")
			}
		})
	}
	if t.info.Session.Protocol == "ssh" {
		for _, up := range []bool{true, false} {
			d.item(firstIf(up, "upload", "download"), firstIf(up, "SCP upload", "SCP download"), t.title(), func() {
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
	if model.FilesOnly(t.info.Session.Protocol) {
		return
	}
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
