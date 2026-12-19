// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"fmt"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

const (
	zoomMin     = 80
	zoomMax     = 150
	zoomDefault = 100
	zoomStep    = 10
)

func normalizeZoom(percent int) int {
	if percent < zoomMin || percent > zoomMax || percent%zoomStep != 0 {
		return zoomDefault
	}
	return percent
}

func (s *State) zoomFactor() float32 {
	if s == nil {
		return 1
	}
	return float32(normalizeZoom(s.interfaceZoom)) / 100
}

func (s *State) applyZoom(steps int, reset bool) bool {
	old := normalizeZoom(s.interfaceZoom)
	next := min(max(old+steps*zoomStep, zoomMin), zoomMax)
	if reset {
		next = zoomDefault
	}
	s.status = fmt.Sprintf(s.messages.Tools.StatusZoomFmt, next)
	return s.setInterfaceZoom(next)
}

// Settings loaded from a sibling window need the same grid and panel reflow.
func (s *State) setInterfaceZoom(next int) bool {
	old := normalizeZoom(s.interfaceZoom)
	if next == old {
		return false
	}
	s.interfaceZoom = next
	if s.viewport.Width > 0 && s.viewport.Height > 0 {
		s.Resize(scaleSize(s.viewport, float32(old)/float32(next)))
	}
	s.invalidateWindow()
	s.invalidateRemoteToolsWindows()
	for _, w := range s.sftpWindows {
		if w.window != nil && !w.closed {
			w.window.Invalidate()
		}
	}
	if s.fileWindows.window != nil {
		s.fileWindows.window.Invalidate()
	}
	for _, d := range s.fileWindows.documents {
		if d != nil {
			d.invalidateWindows()
		}
	}
	return true
}

func scaleSize(s gfx.Size, z float32) gfx.Size {
	return gfx.Size{Width: s.Width * z, Height: s.Height * z}
}

func scaleRect(r gfx.Rect, z float32) gfx.Rect {
	return gfx.Rect{X: r.X * z, Y: r.Y * z, Width: r.Width * z, Height: r.Height * z}
}

func (s *State) windowPoint(screen gfx.Point, frame gfx.Rect) gfx.Point {
	z := s.zoomFactor()
	return gfx.Point{X: (screen.X - frame.X) / z, Y: (screen.Y - frame.Y) / z}
}

func layoutPointer(e gfx.PointerEvent, z float32) gfx.PointerEvent {
	e.X /= z
	e.Y /= z
	e.Viewport = scaleSize(e.Viewport, 1/z)
	// ScreenX and ScreenY are desktop coordinates, used to move windows.
	return e
}

// Layout uses unzoomed units. Convert the completed frame to window points
// before Viva hit-tests it or submits it to the native renderer. In particular,
// text is rasterised at the final size, including the terminal's cell grid.
type zoomFrame struct {
	coverage []gfx.StrokeCoverage
}

func (f *zoomFrame) paint(c *gfx.Canvas, size gfx.Size, z float32, paint func(*gfx.Canvas, gfx.Size)) {
	if z == 1 {
		paint(c, size)
		return
	}
	dpi := c.PixelScale()
	left, right := c.TitlebarInsets()
	c.SetPixelScale(dpi * z)
	c.SetTitlebarInsets(left/z, right/z)
	if e, consumed, ok := c.PointerPass(); ok && !consumed {
		c.BeginPointerPass(layoutPointer(e, z))
	}
	paint(c, scaleSize(size, 1/z))
	c.SetPixelScale(dpi)
	c.SetTitlebarInsets(left, right)
	// A transformed display list must not be replayed as layout coordinates.
	c.KeepPrevious(false)
	f.transform(c, z)
}

func (f *zoomFrame) transform(c *gfx.Canvas, z float32) {
	for i := range c.Rectangles() {
		r := &c.Rectangles()[i]
		r.Bounds = scaleRect(r.Bounds, z)
		r.Radius *= z
		if r.HasClip {
			r.ClipOf = scaleRect(r.ClipOf, z)
		}
	}
	for i := range c.Shadows() {
		r := &c.Shadows()[i]
		r.Bounds = scaleRect(r.Bounds, z)
		r.Radius *= z
		r.Style.OffsetX *= z
		r.Style.OffsetY *= z
		r.Style.Blur *= z
		r.Style.Spread *= z
		if r.HasClip {
			r.ClipOf = scaleRect(r.ClipOf, z)
		}
	}
	f.coverage = f.coverage[:0]
	for i := range c.Triangles() {
		t := &c.Triangles()[i]
		for j := range t.Points {
			t.Points[j].X *= z
			t.Points[j].Y *= z
		}
		if t.Coverage != nil {
			// Cached icons can share stroke geometry. Keep our own scaled copy.
			f.coverage = append(f.coverage, *t.Coverage)
			t.Coverage = &f.coverage[len(f.coverage)-1]
			for j := range t.Coverage.Points {
				t.Coverage.Points[j].X *= z
				t.Coverage.Points[j].Y *= z
			}
		}
		if t.HasClip {
			t.ClipOf = scaleRect(t.ClipOf, z)
		}
	}
	for i := range c.Images() {
		r := &c.Images()[i]
		r.Bounds = scaleRect(r.Bounds, z)
		r.Radius *= z
		if r.HasClip {
			r.ClipOf = scaleRect(r.ClipOf, z)
		}
	}
	for i := range c.NativeViews() {
		r := &c.NativeViews()[i]
		r.Bounds = scaleRect(r.Bounds, z)
		if r.HasClip {
			r.ClipOf = scaleRect(r.ClipOf, z)
		}
	}
	for i := range c.Texts() {
		t := &c.Texts()[i]
		t.Bounds = scaleRect(t.Bounds, z)
		t.Style.Size *= z
		t.CellWidth *= z
		t.Baseline *= z
		if t.HasClip {
			t.ClipOf = scaleRect(t.ClipOf, z)
		}
		if t.HasQuad {
			for j := range t.Quad {
				t.Quad[j].X *= z
				t.Quad[j].Y *= z
			}
		}
	}
	for i := range c.Hits() {
		h := &c.Hits()[i]
		h.Bounds = scaleRect(h.Bounds, z)
	}
	for i := range c.HitTexts() {
		t := &c.HitTexts()[i]
		t.Bounds = scaleRect(t.Bounds, z)
		t.Size *= z
		t.Scroll *= z
		if t.Placement != nil {
			t.Placement = zoomPlacement{t.Placement, z}
		}
	}
}

type zoomPlacement struct {
	gfx.TextPlacement
	z float32
}

func (p zoomPlacement) OffsetAt(at gfx.Point) (int, bool) {
	return p.TextPlacement.OffsetAt(gfx.Point{X: at.X / p.z, Y: at.Y / p.z})
}
func (p zoomPlacement) CaretBounds() (gfx.Rect, bool) {
	r, ok := p.TextPlacement.CaretBounds()
	return scaleRect(r, p.z), ok
}

// Decorate the outermost handlers so page controls and workbench handlers
// receive the same coordinates. Window frames and native chrome stay unscaled.
func zoomInput(cfg app.Config, factor func() float32) app.Config {
	if fn := cfg.OnPointer; fn != nil {
		cfg.OnPointer = func(e gfx.PointerEvent) gfx.EventResult {
			return fn(layoutPointer(e, factor()))
		}
	}
	if fn := cfg.OnScroll; fn != nil {
		cfg.OnScroll = func(e gfx.ScrollEvent) gfx.EventResult {
			z := factor()
			e.X /= z
			e.Y /= z
			e.Viewport = scaleSize(e.Viewport, 1/z)
			return fn(e)
		}
	}
	if fn := cfg.OnResize; fn != nil {
		cfg.OnResize = func(size gfx.Size) { fn(scaleSize(size, 1/factor())) }
	}
	if fn := cfg.OnFileDrop; fn != nil {
		cfg.OnFileDrop = func(e gfx.FileDropEvent) gfx.EventResult {
			z := factor()
			e.X /= z
			e.Y /= z
			return fn(e)
		}
	}
	if fn := cfg.TextInput; fn != nil {
		var native app.TextInput
		cfg.TextInput = func(ctx app.TextInputContext) *app.TextInput {
			z := factor()
			if z == 1 {
				return fn(ctx)
			}
			ctx.Bounds = scaleRect(ctx.Bounds, 1/z)
			ctx.TextBounds = scaleRect(ctx.TextBounds, 1/z)
			ctx.FontSize /= z
			ctx.TextScroll /= z
			input := fn(ctx)
			if input == nil {
				return nil
			}
			native = *input
			native.Bounds = scaleRect(input.Bounds, z)
			native.FontSize *= z
			return &native
		}
	}
	return cfg
}

func zoomChildWindow(cfg app.Config, owner func() *State) app.Config {
	factor := func() float32 { return owner().zoomFactor() }
	var frame zoomFrame
	paint := cfg.Paint
	cfg.Paint = func(c *gfx.Canvas, size gfx.Size) { frame.paint(c, size, factor(), paint) }
	return zoomInput(cfg, factor)
}
