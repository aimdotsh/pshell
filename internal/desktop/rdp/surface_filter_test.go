// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package rdp

import (
	"sync"
	"testing"
	"time"

	"pshell/internal/desktop"
)

type filteredPictureSink struct {
	width, height int
	updates       int
}

func (s *filteredPictureSink) Resize(w, h int)                        { s.width, s.height = w, h }
func (s *filteredPictureSink) Update(_, _, _, _ int, _ []byte, _ int) { s.updates++ }

func TestSurfaceFilterOnlyUploadsCompletedUpdates(t *testing.T) {
	wakes := make(chan struct{}, 4)
	started := make(chan desktop.Rect, 2)
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	session := &Session{
		width: 160, height: 100, sized: true, levels: desktop.DisplayLevelsClean,
		dirty: []desktop.Rect{{Width: 160, Height: 100}},
		opts:  desktop.Options{Notify: func() { wakes <- struct{}{} }},
	}
	read := func(buffer []byte, x, y, w, h, rows int, emit func(int, int, int, int, []byte, int)) {
		started <- desktop.Rect{X: x, Y: y, Width: w, Height: h}
		<-release
		emit(x, y, w, h, buffer, w*4)
	}
	sink := &filteredPictureSink{}
	present := func() bool {
		session.pictureMu.Lock()
		return session.presentFiltered(sink, read)
	}
	returned := make(chan bool, 1)
	go func() { returned <- present() }()
	select {
	case changed := <-returned:
		if changed || sink.updates != 0 {
			t.Fatal("Present uploaded a frame before the worker could read it")
		}
	case <-time.After(time.Second):
		t.Fatal("Present was blocked by the framebuffer reader")
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("the first filtered frame did not start")
	}
	session.markDirty(70, 50, 2, 2)
	session.markDirty(72, 51, 3, 4)
	if present() {
		t.Fatal("Present uploaded a partial result")
	}

	unblock()
	select {
	case <-wakes:
	case <-time.After(time.Second):
		t.Fatal("filter did not notify the display")
	}
	if !present() || sink.updates != 1 || sink.width != 160 || sink.height != 100 {
		t.Fatalf("completed frame was not uploaded or sized: %+v", sink)
	}
	select {
	case next := <-started:
		if next.X > 70 || next.Y > 50 || next.X+next.Width < 75 || next.Y+next.Height < 55 {
			t.Fatalf("updates that arrived during filtering were lost: %+v", next)
		}
	case <-time.After(time.Second):
		t.Fatal("no follow-up filter pass")
	}
	select {
	case <-wakes:
	case <-time.After(time.Second):
		t.Fatal("follow-up filter pass did not finish")
	}
}

func TestSurfaceFilterDropsOldModeAfterSwitch(t *testing.T) {
	wakes := make(chan struct{}, 4)
	readStarted := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	session := &Session{
		width: 64, height: 64, sized: true, levels: desktop.DisplayLevelsClean,
		dirty: []desktop.Rect{{Width: 64, Height: 64}},
		opts:  desktop.Options{Notify: func() { wakes <- struct{}{} }},
	}
	session.pictureMu.Lock()
	session.presentFiltered(&filteredPictureSink{}, func(buffer []byte, x, y, w, h, _ int, emit func(int, int, int, int, []byte, int)) {
		close(readStarted)
		<-release
		emit(x, y, w, h, buffer, w*4)
	})
	select {
	case <-readStarted:
	case <-time.After(time.Second):
		t.Fatal("filter pass did not start")
	}
	session.SetDisplayLevels(desktop.DisplayLevelsFull)
	<-wakes
	unblock()
	select {
	case <-wakes:
	case <-time.After(time.Second):
		t.Fatal("filter pass did not finish")
	}
	session.pictureMu.Lock()
	defer session.pictureMu.Unlock()
	if session.surfaceFilter.ready != nil || session.surfaceFilter.working ||
		!session.sized || len(session.dirty) != 1 || session.dirty[0].Width != 64 {
		t.Fatal("switching to full range leaked a filtered frame or lost the resize")
	}
}

func TestSurfaceFilterKeepsDistantDamageInSeparateTiles(t *testing.T) {
	const width, height = 3840, 2160
	session := &Session{width: width, height: height, levels: desktop.DisplayLevelsClean}
	session.markDirty(80, 80, 2, 2)
	session.markDirty(width-80, height-80, 2, 2)
	session.pictureMu.Lock()
	defer session.pictureMu.Unlock()
	filter := &session.surfaceFilter
	first := filter.take(width, height)
	if first != (desktop.Rect{X: 0, Y: 0, Width: surfaceTileSize, Height: surfaceTileSize}) {
		t.Fatalf("first tile = %+v", first)
	}
	// Even if the first tile changes continuously, the next turn must show the
	// far tile rather than preparing the first one again.
	filter.damage(desktop.Rect{X: 80, Y: 80, Width: 2, Height: 2}, width, height)
	last := filter.take(width, height)
	if last.X+last.Width != width || last.Y+last.Height != height || last.Width > surfaceTileSize || last.Height > surfaceTileSize {
		t.Fatalf("far tile = %+v", last)
	}
	if next := filter.take(width, height); next != first {
		t.Fatalf("updated first tile was lost: %+v", next)
	}
	if next := filter.take(width, height); !next.Empty() {
		t.Fatalf("unchanged pixels between the tiles were queued: %+v", next)
	}
}

func TestSurfaceFilterReleaseBuffers(t *testing.T) {
	var filter surfaceFilter
	filter.buffer = make([]byte, 4096)
	filter.pending = []bool{true, false, true}
	filter.ready = &filteredPicture{pixels: make([]byte, 1024)}
	beforeVersion := filter.version

	filter.releaseBuffers()

	if filter.version == beforeVersion {
		t.Fatal("releaseBuffers did not advance filter version")
	}
	if filter.buffer != nil || filter.ready != nil || filter.pending != nil {
		t.Fatal("releaseBuffers left pixel or tile buffers allocated")
	}
}
