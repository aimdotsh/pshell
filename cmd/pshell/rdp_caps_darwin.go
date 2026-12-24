//go:build darwin && cgo && !vivahead

package main

/*
#cgo LDFLAGS: -framework AppKit -framework GameController
void pshellWatchCapsLock(int enabled);
*/
import "C"

import (
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"pshell/internal/workbench"
)

// The keyboard is shared by all windows. AppKit lifecycle callbacks and the
// single button handler are serialized on the main thread.
type capsWindow struct {
	canvas *gfx.Canvas
	target gfx.ID
	press  func(gfx.ID)
}

var capsOwner *capsWindow

//export pshellCapsLockPressed
func pshellCapsLockPressed() {
	if w := capsOwner; w != nil && w.target == w.canvas.Focused() {
		w.press(w.target)
	}
}

func bindRDPCapsLock(config *app.Config, state *workbench.State, canvas *gfx.Canvas) {
	bindCapsWindow(config, canvas, state.RDPCapsLockEnabled, state.RDPCapsLock, func(on bool) {
		if on {
			C.pshellWatchCapsLock(1)
		} else {
			C.pshellWatchCapsLock(0)
		}
	})
}

func bindCapsWindow(config *app.Config, canvas *gfx.Canvas, enabled func(gfx.ID) bool, press func(gfx.ID), watch func(bool)) {
	w := &capsWindow{canvas: canvas, press: press}
	active := false
	update := func() {
		target := canvas.Focused()
		if active && enabled(target) {
			if capsOwner != w || w.target != target {
				w.target = target
				capsOwner = w
				watch(true)
			}
		} else if capsOwner == w {
			capsOwner = nil
			watch(false)
		}
	}
	activate, deactivate, closeWindow, paint := config.OnActivate, config.OnDeactivate, config.OnClosed, config.Paint
	config.OnActivate = func() {
		active = true
		if activate != nil {
			activate()
		}
		update()
	}
	config.OnDeactivate = func() gfx.EventResult {
		active = false
		update()
		if deactivate != nil {
			return deactivate()
		}
		return gfx.EventResult{}
	}
	config.OnClosed = func() {
		active = false
		update()
		if closeWindow != nil {
			closeWindow()
		}
	}
	config.Paint = func(c *gfx.Canvas, size gfx.Size) {
		paint(c, size)
		update()
	}
}
