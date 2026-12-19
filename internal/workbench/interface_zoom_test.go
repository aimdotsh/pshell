//go:build darwin || windows || linux

package workbench

import (
	"fmt"
	"math"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/keymap"
	"pshell/internal/i18n"
)

func TestInterfaceZoomMenuAndDialog(t *testing.T) {
	for _, percent := range []int{80, 100, 120, 150} {
		t.Run(fmt.Sprint(percent), func(t *testing.T) {
			s := newTestState(t, testOptions(t))
			s.setLanguage(i18n.Chinese)
			s.interfaceZoom = percent
			view := hostFormEditMenuView(t, s)
			z := float32(percent) / 100
			if math.Abs(float64(s.viewport.Width*z-1100)) > 0.01 {
				t.Fatalf("viewport %+v", s.viewport)
			}
			settings := hostFilterContextHit(t, view, hitSettings)
			if settings.Bounds.Y+settings.Bounds.Height > 820.01 {
				t.Fatalf("settings outside sidebar: %+v", settings.Bounds)
			}
			hostFilterContextClick(t, view, hitImportMenu, false)
			hostFilterContextShot(t, view, fmt.Sprintf("menu-%d", percent))
			var menu gfx.Hit
			for _, h := range view.Snapshot().Hits {
				if h.Label == s.messages.SSHConfigDefaultImport && !h.Container && !h.IsLabel {
					menu = h
					break
				}
			}
			if menu.Bounds.Width < 180*z || menu.Bounds.Height < 28*z || menu.Bounds.X+menu.Bounds.Width > 1100.01 {
				t.Fatalf("menu at %d%%: %+v", percent, menu)
			}
			if err := view.Keys("Escape"); err != nil {
				t.Fatal(err)
			}
			if err := view.Rest(); err != nil {
				t.Fatal(err)
			}
			hostFilterContextClick(t, view, hitAddHost, false)
			if s.modal != modalNewHost {
				t.Fatal("scaled button did not open the host dialog")
			}
			hostFilterContextClick(t, view, hitDialogAddress, false)
			if err := view.Type("abc"); err != nil {
				t.Fatal(err)
			}
			hostFilterContextShot(t, view, fmt.Sprintf("dialog-%d", percent))
			if s.editor.address.String() != "abc" {
				t.Fatalf("typing in the scaled field produced %q", s.editor.address.String())
			}
		})
	}
}

func TestInterfaceZoomSettingsAndReset(t *testing.T) {
	s := newTestState(t, testOptions(t))
	s.setLanguage(i18n.Chinese)
	s.Click(hitSettings)
	s.selectSettingsCategory(settingsAppearance)
	view := hostFormEditMenuView(t, s)
	hostFilterContextClick(t, view, hitSettingsZoomUp, false)
	if s.interfaceZoom != 110 {
		t.Fatalf("zoom = %v", s.interfaceZoom)
	}
	hostFilterContextShot(t, view, "appearance-110")
	hostFilterContextClick(t, view, hitSettingsZoomReset, false)
	if s.interfaceZoom != 100 {
		t.Fatalf("zoom reset = %v", s.interfaceZoom)
	}
	if !s.scrollWindow(gfx.ScrollEvent{Modifiers: keymap.Primary, DeltaY: 120}).Handled || s.interfaceZoom != 90 {
		t.Fatal("wheel did not zoom the settings page")
	}
	for _, v := range []int{-1, 0, 50, 81, 99999} {
		if normalizeZoom(v) != 100 {
			t.Fatalf("invalid zoom %d did not fall back to 100%%", v)
		}
	}
}

func TestInterfaceZoomRoutesWindowCoordinates(t *testing.T) {
	var p gfx.PointerEvent
	var scroll gfx.ScrollEvent
	var drop gfx.FileDropEvent
	var size gfx.Size
	field := app.TextInput{Bounds: gfx.Rect{X: 40, Width: 100}, FontSize: 14}
	cfg := zoomInput(app.Config{
		OnPointer:  func(e gfx.PointerEvent) gfx.EventResult { p = e; return gfx.EventResult{} },
		OnScroll:   func(e gfx.ScrollEvent) gfx.EventResult { scroll = e; return gfx.EventResult{} },
		OnFileDrop: func(e gfx.FileDropEvent) gfx.EventResult { drop = e; return gfx.EventResult{} },
		OnResize:   func(s gfx.Size) { size = s },
		TextInput: func(ctx app.TextInputContext) *app.TextInput {
			if ctx.Bounds.X != 40 || ctx.FontSize != 14 {
				t.Fatalf("layout input: %+v", ctx)
			}
			return &field
		},
	}, func() float32 { return 1.5 })
	v := gfx.Size{Width: 1200, Height: 900}
	cfg.OnPointer(gfx.PointerEvent{X: 60, Y: 30, ScreenX: 210, Viewport: v})
	cfg.OnScroll(gfx.ScrollEvent{X: 60, Y: 30, Viewport: v})
	cfg.OnFileDrop(gfx.FileDropEvent{X: 60, Y: 30})
	cfg.OnResize(v)
	if p.X != 40 || p.Y != 20 || p.ScreenX != 210 || scroll.X != 40 || scroll.Y != 20 || drop.X != 40 || drop.Y != 20 || size.Width != 800 || size.Height != 600 || p.Viewport != size || scroll.Viewport != size {
		t.Fatalf("pointer=%+v scroll=%+v drop=%+v size=%+v", p, scroll, drop, size)
	}
	for range 2 {
		native := cfg.TextInput(app.TextInputContext{Bounds: gfx.Rect{X: 60}, FontSize: 21})
		if native.Bounds.X != 60 || native.FontSize != 21 || field.FontSize != 14 {
			t.Fatalf("native text bounds %+v font %v", native.Bounds, native.FontSize)
		}
	}
}

func TestInterfaceZoomSmallWindow(t *testing.T) {
	s := newTestState(t, testOptions(t))
	s.setLanguage(i18n.Chinese)
	s.interfaceZoom = zoomMax
	v, err := headless.Open(s.WindowConfig(app.Config{
		Width: MinimumWindowWidth, Height: MinimumWindowHeight, Tree: Tree(), Paint: s.Paint,
		OnKey: s.Key, OnShortcut: s.Shortcut, OnPointer: s.Pointer, OnScroll: s.Scroll, OnResize: s.Resize,
	}), nil, headless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	if err := v.Rest(); err != nil {
		t.Fatal(err)
	}
	if err := v.Scroll(gfx.ScrollEvent{X: 120, Y: 240, DeltaY: 420, Precise: true}); err != nil {
		t.Fatal(err)
	}
	if err := v.Rest(); err != nil {
		t.Fatal(err)
	}
	hostFilterContextHit(t, v, hitNotes)
	hostFilterContextClick(t, v, hitSettings, false)
	hostFilterContextClick(t, v, hitSettingsCategoryList.At(int(settingsAppearance)), false)
	hostFilterContextShot(t, v, "small-appearance")
	hostFilterContextClick(t, v, hitSettingsZoomReset, false)
	if s.interfaceZoom != zoomDefault {
		t.Fatal("reset inaccessible in the smallest window")
	}
}

func TestInterfaceZoomFrameStaysSharpAndSteady(t *testing.T) {
	s := newTestState(t, testOptions(t))
	s.interfaceZoom = 120
	var c gfx.Canvas
	c.SetPixelScale(2)
	c.SetTitlebarInsets(90, 0)
	paint := func() {
		c.Reset()
		s.Paint(&c, gfx.Size{Width: 1440, Height: 960})
	}
	paint()
	if s.pixelScale != 2.4 || s.titlebarLeading != 75 || c.PixelScale() != 2 {
		t.Fatalf("layout dpi=%v titlebar=%v display=%v", s.pixelScale, s.titlebarLeading, c.PixelScale())
	}
	if allocs := testing.AllocsPerRun(30, paint); allocs != 0 {
		t.Fatalf("steady zoom paint allocations %v", allocs)
	}
}
