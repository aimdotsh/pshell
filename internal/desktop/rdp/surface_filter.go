// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package rdp

import "pshell/internal/desktop"

const surfaceTileSize = 256

// surfaceFilter keeps one in-flight update. The RDP reader may receive more
// damage while it runs; the next update coalesces that damage. Its fields are
// guarded by Session.pictureMu.
type surfaceFilter struct {
	working bool
	version uint64
	ready   *filteredPicture
	buffer  []byte
	pending []bool
	next    int
}

type filteredPicture struct {
	rect           desktop.Rect
	pixels         []byte
	offset, stride int
}

type readPictureRect func([]byte, int, int, int, int, int, func(int, int, int, int, []byte, int))

func (filter *surfaceFilter) reset() {
	filter.version++
	filter.ready = nil
	filter.pending = filter.pending[:0]
	filter.next = 0
}

// releaseBuffers 释放后台非活跃或已关闭会话的滤波临时像素缓冲与瓦片位图，降低常驻内存占用。
func (filter *surfaceFilter) releaseBuffers() {
	filter.version++
	filter.ready = nil
	filter.buffer = nil
	filter.pending = nil
	filter.next = 0
}

// damage marks output tiles whose filter neighbourhood changed. Distant edits
// stay separate, and repeated damage to a pending tile needs only one read.
func (filter *surfaceFilter) damage(rect desktop.Rect, width, height int) {
	rect = rect.Expand(desktop.SurfaceCleanMargin, width, height)
	if rect.Empty() || width <= 0 || height <= 0 {
		return
	}
	columns := (width + surfaceTileSize - 1) / surfaceTileSize
	rows := (height + surfaceTileSize - 1) / surfaceTileSize
	if len(filter.pending) != columns*rows {
		if cap(filter.pending) < columns*rows {
			filter.pending = make([]bool, columns*rows)
		} else {
			filter.pending = filter.pending[:columns*rows]
			clear(filter.pending)
		}
	}
	firstX, lastX := rect.X/surfaceTileSize, (rect.X+rect.Width-1)/surfaceTileSize
	firstY, lastY := rect.Y/surfaceTileSize, (rect.Y+rect.Height-1)/surfaceTileSize
	for y := firstY; y <= lastY; y++ {
		for x := firstX; x <= lastX; x++ {
			filter.pending[y*columns+x] = true
		}
	}
}

func (filter *surfaceFilter) take(width, height int) desktop.Rect {
	columns := (width + surfaceTileSize - 1) / surfaceTileSize
	for offset := range len(filter.pending) {
		index := (filter.next + offset) % len(filter.pending)
		if filter.pending[index] {
			filter.pending[index] = false
			filter.next = (index + 1) % len(filter.pending)
			x, y := index%columns*surfaceTileSize, index/columns*surfaceTileSize
			return desktop.Rect{X: x, Y: y, Width: min(surfaceTileSize, width-x), Height: min(surfaceTileSize, height-y)}
		}
	}
	return desktop.Rect{}
}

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
	if !filter.working {
		for _, rect := range session.dirty {
			filter.damage(rect, width, height)
		}
		session.dirty = session.dirty[:0]
		next = filter.take(width, height)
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
		dst.Update(rect.X, rect.Y, rect.Width, rect.Height, ready.pixels[ready.offset:], ready.stride)
	}
	if !next.Empty() {
		// Reuse the previous update after the surface has copied its pixels.
		go session.prepareFiltered(next, next.Expand(desktop.SurfaceCleanMargin, width, height), buffer, levels, version, read)
	}
	return ready != nil
}

func (session *Session) prepareFiltered(tile, region desktop.Rect, buffer []byte, levels desktop.DisplayLevels, version uint64, read readPictureRect) {
	need := region.Width * region.Height * 4
	if cap(buffer) < need {
		buffer = make([]byte, need)
	}
	var pixels []byte
	var stride int
	// Read one tile and its neighbour pixels. Publish only the core after the
	// framebuffer lock is released, so tile edges get the same filter context.
	read(buffer[:need], region.X, region.Y, region.Width, region.Height, region.Height, func(x, y, w, h int, copied []byte, pitch int) {
		if (desktop.Rect{X: x, Y: y, Width: w, Height: h}) == region {
			pixels, stride = copied, pitch
		}
	})
	if len(pixels) > 0 {
		levels.ApplyBGRA(pixels, region.Width, region.Height, stride)
	}

	session.pictureMu.Lock()
	filter := &session.surfaceFilter
	filter.working = false
	if filter.version == version && len(pixels) > 0 {
		filter.ready = &filteredPicture{rect: tile, pixels: pixels, stride: stride,
			offset: (tile.Y-region.Y)*stride + (tile.X-region.X)*4}
	} else if session.levels.UsesSurfaceClean() {
		filter.buffer = buffer
	}
	session.pictureMu.Unlock()
	session.wake()
}
