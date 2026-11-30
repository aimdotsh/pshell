// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package rdp

import "pshell/internal/desktop"

// surfaceFilter keeps one in-flight update. The RDP reader may receive more
// damage while it runs; the next update coalesces that damage. Its fields are
// guarded by Session.pictureMu.
type surfaceFilter struct {
	working bool
	version uint64
	ready   *filteredPicture
	buffer  []byte
}

type filteredPicture struct {
	rect   desktop.Rect
	pixels []byte
}

type readPictureRect func([]byte, int, int, int, int, int, func(int, int, int, int, []byte, int))

// presentFiltered starts a worker or consumes its completed picture. The caller
// holds pictureMu. Only Present can touch the display surface.
func (session *Session) presentFiltered(dst desktop.Presenter, read readPictureRect) bool {
	filter := &session.surfaceFilter
	ready, buffer := filter.ready, filter.buffer
	filter.ready = nil
	if ready != nil {
		buffer = ready.pixels
	}
	resize := ready != nil && session.sized
	if resize {
		session.sized = false
	}
	width, height := session.width, session.height
	levels, version := session.levels, filter.version

	var next desktop.Rect
	if !filter.working && len(session.dirty) != 0 {
		next = session.dirty[0]
		for _, rect := range session.dirty[1:] {
			next = next.Union(rect)
		}
		next = next.Expand(desktop.SurfaceCleanMargin, width, height)
		session.dirty = session.dirty[:0]
	}
	if next.Empty() {
		filter.buffer = buffer
	} else {
		filter.buffer = nil
		filter.working = true
	}
	session.pictureMu.Unlock()

	if ready != nil {
		if resize {
			dst.Resize(width, height)
		}
		rect := ready.rect
		dst.Update(rect.X, rect.Y, rect.Width, rect.Height, ready.pixels, rect.Width*4)
	}
	if !next.Empty() {
		// Reuse the previous update after the surface has copied its pixels.
		go session.prepareFiltered(next, buffer, levels, version, read)
	}
	return ready != nil
}

func (session *Session) prepareFiltered(rect desktop.Rect, buffer []byte, levels desktop.DisplayLevels, version uint64, read readPictureRect) {
	need := rect.Width * rect.Height * 4
	if cap(buffer) < need {
		buffer = make([]byte, need)
	}
	update := filteredPicture{}
	// Request the rectangle in one band. The callback only records the copied
	// pixels; the decoder can resume as soon as the read releases its lock.
	read(buffer[:need], rect.X, rect.Y, rect.Width, rect.Height, rect.Height, func(x, y, w, h int, pixels []byte, _ int) {
		update = filteredPicture{rect: desktop.Rect{X: x, Y: y, Width: w, Height: h}, pixels: pixels}
	})
	if !update.rect.Empty() {
		levels.ApplyBGRA(update.pixels, update.rect.Width, update.rect.Height, update.rect.Width*4)
	}

	session.pictureMu.Lock()
	filter := &session.surfaceFilter
	filter.working = false
	if filter.version == version && !update.rect.Empty() {
		filter.ready = &update
	} else if session.levels.UsesSurfaceClean() {
		filter.buffer = buffer
	}
	session.pictureMu.Unlock()
	session.wake()
}
