//go:build darwin && cgo && !vivahead

package main

import (
	"slices"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestCapsLockFollowsOnlyTheActiveWindowAndPicture(t *testing.T) {
	var events []gfx.ID
	var subscriptions []bool
	var tree gfx.Tree
	pictures := tree.Feature("pictures")
	first, second := pictures.At(1), pictures.At(2)
	window := func(target gfx.ID) (*app.Config, *gfx.Canvas) {
		c := &gfx.Canvas{}
		c.SetInteraction(gfx.ID{}, gfx.ID{}, target, true)
		config := &app.Config{Paint: func(*gfx.Canvas, gfx.Size) {}}
		bindCapsWindow(config, c, func(id gfx.ID) bool { return !id.IsZero() },
			func(id gfx.ID) { events = append(events, id) },
			func(on bool) { subscriptions = append(subscriptions, on) })
		t.Cleanup(config.OnClosed)
		return config, c
	}
	a, ca := window(first)
	b, cb := window(second)
	a.Paint(ca, gfx.Size{})
	pshellCapsLockPressed() // inactive
	a.OnActivate()
	a.Paint(ca, gfx.Size{})
	pshellCapsLockPressed()
	ca.SetInteraction(gfx.ID{}, gfx.ID{}, second, true)
	pshellCapsLockPressed() // stale target before paint
	a.Paint(ca, gfx.Size{})
	pshellCapsLockPressed()
	a.OnDeactivate()
	pshellCapsLockPressed()
	b.OnActivate()
	a.OnClosed() // closing an inactive window cannot disable its successor
	pshellCapsLockPressed()
	cb.SetInteraction(gfx.ID{}, gfx.ID{}, gfx.ID{}, false)
	b.Paint(cb, gfx.Size{})
	pshellCapsLockPressed()
	b.OnClosed()
	if !slices.Equal(events, []gfx.ID{first, second, second}) || !slices.Equal(subscriptions, []bool{true, true, false, true, false}) || capsOwner != nil {
		t.Fatalf("sent %v, subscriptions %v, owner %p", events, subscriptions, capsOwner)
	}
}
