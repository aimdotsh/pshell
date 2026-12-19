package workbench

import (
	"context"
	"errors"
	"fmt"
	"path"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"pshell/internal/remotetools"
	"pshell/internal/sshconn"
)

type containerBrowser struct {
	dir, notice string
	entries     []remotetools.ContainerEntry
	page        int
	request     uint64
	cancel      context.CancelFunc
}

func (b *containerBrowser) stop() {
	b.request++
	if b.cancel != nil {
		b.cancel()
		b.cancel = nil
	}
}

func (s *State) containerFileSession() (*Session, bool) {
	d := &s.remote.containerDetails
	if !d.open || !d.container.Running() || s.remote.stale {
		return nil, false
	}
	session, ok := s.remoteSession()
	return session, ok && session.conn != nil && session.phase == sshconn.PhaseConnected && !session.host.InteractiveOnly && session.host.System != sshconn.SystemWindows
}

func (s *State) browseContainer(dir string) {
	if dir == "" {
		dir = "/"
	}
	s.containerFileRequest(dir, "")
}

func (s *State) downloadContainerFile(name string) {
	d := &s.remote.containerDetails
	if _, ok := s.containerFileSession(); !ok || d.files.cancel != nil || d.tab != hitRemoteContainerFiles {
		return
	}
	serial, request, file := d.serial, d.files.request, path.Join(d.files.dir, name)
	save := s.options.SaveFile
	if s.remoteWindow != nil {
		save = s.remoteWindow.owner.options.SaveFile
	}
	if save == nil {
		return
	}
	dest, err := save(app.SaveFileOptions{Title: s.messages.SFTPDownload, SuggestedName: safeLocalName(name)})
	if d.serial != serial || d.files.request != request || d.tab != hitRemoteContainerFiles {
		return
	}
	if err != nil {
		d.files.notice = s.messages.Tools.ContainerReadFailed
		return
	}
	if dest != "" {
		s.containerFileRequest(file, dest)
	}
}

// Only a confirmed native save dialog supplies a destination. Never join a
// remote filename to a local directory or reuse an SSH command on reconnect.
func (s *State) containerFileRequest(source, dest string) {
	d := &s.remote.containerDetails
	b := &d.files
	if d.tab != hitRemoteContainerFiles || b.cancel != nil {
		return
	}
	session, ok := s.containerFileSession()
	if !ok {
		b.notice = s.messages.Tools.RemoteRefreshRequired
		return
	}
	ctx, cancel := context.WithTimeout(s.remoteToolsContext(), time.Minute)
	b.request++
	b.cancel = cancel
	b.notice = s.messages.Tools.RemoteLoading
	serial, request, id, container, conn := d.serial, b.request, s.remote.session, d.container, session.conn
	runner := remotetools.ForSystem(commandRunnerFor(session), session.host.System.String())
	go func() {
		defer cancel()
		var entries []remotetools.ContainerEntry
		var err error
		if dest == "" {
			entries, err = remotetools.ListContainerFiles(ctx, runner, container, source)
		} else {
			var data []byte
			data, err = remotetools.ReadContainerFile(ctx, runner, container, source)
			if err == nil && ctx.Err() == nil {
				err = writePrivateAtomic(dest, data)
			} else if err == nil {
				err = ctx.Err()
			}
		}
		s.postRemoteToolsUpdate(func(s *State) {
			d := &s.remote.containerDetails
			b := &d.files
			if d.serial != serial || d.tab != hitRemoteContainerFiles || b.request != request || s.remote.session != id {
				return
			}
			b.cancel = nil
			m := s.messages.Tools
			current, ok := s.containerFileSession()
			switch {
			case !ok || current.conn != conn:
				b.notice = m.RemoteRefreshRequired
			case errors.Is(err, remotetools.ErrContainerFileLarge):
				b.notice = m.ContainerTooLarge
			case err != nil:
				b.notice = m.ContainerReadFailed
			case dest != "":
				b.notice = m.ContainerSaved + "  " + dest
			default:
				b.dir, b.entries, b.page, b.notice = source, entries, 0, ""
				if len(entries) == 0 {
					b.notice = m.ContainerEmpty
				}
			}
		})
	}()
}

func (s *State) declareContainerFiles(c ui.C) {
	b := &s.remote.containerDetails.files
	m := s.messages.Tools
	const pageSize = 50
	busy := b.cancel != nil
	ui.Row(c).FillWidth().Height(32).Gap(6).Children(func() {
		if ui.Button(c, "↑").Small().Outline().Disabled(busy || b.dir == "/" || b.dir == "").Clicked() {
			c.After(func() { s.browseContainer(path.Dir(b.dir)) })
		}
		ui.Text(c, b.dir).Grow(1).Ellipsis()
		if len(b.entries) > pageSize {
			if ui.Button(c, "‹").Small().Ghost().Disabled(busy || b.page == 0).Clicked() {
				c.After(func() { b.page-- })
			}
			ui.Text(c, fmt.Sprintf("%d / %d", b.page+1, (len(b.entries)+pageSize-1)/pageSize))
			if ui.Button(c, "›").Small().Ghost().Disabled(busy || (b.page+1)*pageSize >= len(b.entries)).Clicked() {
				c.After(func() { b.page++ })
			}
		}
		if ui.Button(c, m.RemoteRefresh).Small().Outline().Disabled(busy).Clicked() {
			c.After(func() { s.browseContainer(b.dir) })
		}
	})
	if b.notice != "" {
		ui.Text(c, b.notice).FillWidth().Ellipsis().Height(24)
	}
	start := min(b.page*pageSize, len(b.entries))
	ui.Scroll(c.KeyInt(int(b.request) + b.page)).Grow(1).FillWidth().MinHeight(0).Scrollbars().Children(func() {
		for i, e := range b.entries[start:min(start+pageSize, len(b.entries))] {
			row := c.KeyInt(i)
			ui.Row(row).FillWidth().Height(36).Gap(8).Children(func() {
				label := s.messages.SFTPDownload
				if e.Directory {
					label = m.ContainerOpen
				}
				ui.Text(row, e.Name).Grow(1).Ellipsis()
				if ui.Button(row, label).Small().Outline().Disabled(busy).Clicked() {
					c.After(func() {
						if e.Directory {
							s.browseContainer(path.Join(b.dir, e.Name))
						} else {
							s.downloadContainerFile(e.Name)
						}
					})
				}
			})
		}
	})
}
