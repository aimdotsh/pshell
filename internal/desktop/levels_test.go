// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package desktop

import "testing"

func TestDisplayLevelsClampEndpointsAndPreserveMidtones(t *testing.T) {
	if !DisplayLevelsFull.Valid() || !DisplayLevelsClean.Valid() || !DisplayLevelsSoft.Valid() || !DisplayLevelsStudio.Valid() || !DisplayLevelsHigh.Valid() {
		t.Fatal("expected built-in display levels to be valid")
	}
	if DisplayLevels("unknown").Valid() {
		t.Fatal("expected unknown display levels to be invalid")
	}

	orig := []byte{
		240, 242, 238, 0xFF,
		12, 15, 16, 0xFF,
		128, 128, 128, 0xAA,
		222, 222, 222, 0xFF,
	}

	studioBuf := append([]byte(nil), orig...)
	DisplayLevelsStudio.ApplyBGRA(studioBuf, 4, 1, 16)

	if studioBuf[0] != 255 || studioBuf[1] != 255 || studioBuf[2] != 255 || studioBuf[3] != 0xFF {
		t.Fatalf("studio levels did not clamp highlight endpoint to 255: got %v", studioBuf[:4])
	}
	if studioBuf[4] != 0 || studioBuf[5] != 0 || studioBuf[6] != 0 || studioBuf[7] != 0xFF {
		t.Fatalf("studio levels did not clamp shadow endpoint to 0: got %v", studioBuf[4:8])
	}
	if studioBuf[8] < 120 || studioBuf[8] > 140 || studioBuf[11] != 0xAA {
		t.Fatalf("studio levels distorted midtone or alpha unexpectedly: got %v", studioBuf[8:12])
	}
	if studioBuf[12] == 255 {
		t.Fatalf("expected 222 to remain below 255 in studio 16-235 mode, got %d", studioBuf[12])
	}

	highBuf := append([]byte(nil), orig...)
	DisplayLevelsHigh.ApplyBGRA(highBuf, 4, 1, 16)
	if highBuf[12] != 255 || highBuf[13] != 255 || highBuf[14] != 255 {
		t.Fatalf("high contrast levels did not clamp 222 to 255: got %v", highBuf[12:16])
	}
}

func TestFrameDisplayLevelsToggleRestoresOriginalPixels(t *testing.T) {
	frame := NewFrame(nil)
	frame.Resize(2, 1)
	src := []byte{240, 240, 240, 0xFF, 10, 10, 10, 0xFF}
	frame.Update(0, 0, 2, 1, src, 8)

	var got []byte
	presenter := presenterFunc{
		resize: func(int, int) {},
		update: func(_, _, w, h int, pix []byte, _ int) {
			got = append([]byte(nil), pix[:w*h*4]...)
		},
	}

	frame.SetDisplayLevels(DisplayLevelsStudio)
	if !frame.Present(presenter) {
		t.Fatal("expected Present to repaint after changing display levels")
	}
	if got[0] != 255 || got[4] != 0 {
		t.Fatalf("expected clamped pixels [255, 0], got [%d, %d]", got[0], got[4])
	}

	// 切回全色阶后无损恢复底层原始像素 [240, 10]
	frame.SetDisplayLevels(DisplayLevelsFull)
	if !frame.Present(presenter) {
		t.Fatal("expected Present to repaint after restoring full display levels")
	}
	if got[0] != 240 || got[4] != 10 {
		t.Fatalf("expected lossless original pixels [240, 10] after restoring full range, got [%d, %d]", got[0], got[4])
	}
}

type presenterFunc struct {
	resize func(width, height int)
	update func(x, y, width, height int, pix []byte, stride int)
}

func (p presenterFunc) Resize(width, height int) { p.resize(width, height) }
func (p presenterFunc) Update(x, y, width, height int, pix []byte, stride int) {
	p.update(x, y, width, height, pix, stride)
}

func TestDisplayLevelsCleanRemovesTintedMenuNoiseAndKeepsCrispEdges(t *testing.T) {
	const w, h = 64, 24
	buf := make([]byte, w*h*4)
	setPx := func(x, y int, b, g, r byte) {
		at := (y*w + x) * 4
		buf[at], buf[at+1], buf[at+2], buf[at+3] = b, g, r, 0xFF
	}
	getPx := func(pix []byte, x, y int) [3]byte {
		at := (y*w + x) * 4
		return [3]byte{pix[at], pix[at+1], pix[at+2]}
	}

	// 上半区暖米色底板 BGR=(239,246,250)，第 10 行为 1px 立体高光白边 (255,255,255)，下半区为浅灰紫菜单栏 BGR=(231,220,231)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			switch {
			case y < 10:
				setPx(x, y, 239, 246, 250)
			case y == 10:
				setPx(x, y, 255, 255, 255)
			default:
				setPx(x, y, 231, 220, 231)
			}
		}
	}
	// 在暖米色底板与浅灰紫菜单栏上分别叠加宽 6px 的低对比斜向暗纹
	for y := 0; y < h; y++ {
		if y == 10 {
			continue
		}
		for dx := 0; dx < 6; dx++ {
			wx := 20 + y/2 + dx
			if wx < w {
				if y < 10 {
					setPx(wx, y, 230, 236, 240)
				} else {
					setPx(wx, y, 223, 212, 223)
				}
			}
		}
	}
	// 放置菜单栏锐利文字像素与右侧 1px 分隔黑线
	setPx(12, 16, 110, 110, 110)
	for y := 11; y < h; y++ {
		setPx(58, y, 45, 45, 45)
	}

	cleanBuf := append([]byte(nil), buf...)
	DisplayLevelsClean.ApplyBGRA(cleanBuf, w, h, w*4)

	if got := getPx(cleanBuf, 24, 5); got != [3]byte{239, 246, 250} {
		t.Fatalf("warm editor surface noise was not restored to exact background: got %v", got)
	}
	if got := getPx(cleanBuf, 30, 16); got != [3]byte{231, 220, 231} {
		t.Fatalf("gray-purple tab surface noise was not restored to exact tab color: got %v", got)
	}
	if got := getPx(cleanBuf, 30, 10); got != [3]byte{255, 255, 255} {
		t.Fatalf("1px white bevel highlight was altered: got %v", got)
	}
	if got := getPx(cleanBuf, 12, 16); got != [3]byte{110, 110, 110} {
		t.Fatalf("menu text glyph pixel was altered: got %v", got)
	}
	if got := getPx(cleanBuf, 58, 16); got != [3]byte{45, 45, 45} {
		t.Fatalf("1px dark tab divider was altered: got %v", got)
	}

	// 验证 Studio (16-235) 模式下菜单栏底纹同样与周围菜单底色完全一致无残留色差
	studioBuf := append([]byte(nil), buf...)
	DisplayLevelsStudio.ApplyBGRA(studioBuf, w, h, w*4)
	if gotNoise, gotCleanTab := getPx(studioBuf, 30, 16), getPx(studioBuf, 45, 16); gotNoise != gotCleanTab {
		t.Fatalf("studio mode left residual contrast on gray menu tab: noise=%v vs tab=%v", gotNoise, gotCleanTab)
	}
}

func TestFrameSurfaceCleanExpandsSmallDirtyRectWithoutSeams(t *testing.T) {
	const w, h = 48, 12
	frame := NewFrame(nil)
	frame.Resize(w, h)
	base := make([]byte, w*h*4)
	for i := 0; i < len(base); i += 4 {
		base[i], base[i+1], base[i+2], base[i+3] = 231, 220, 231, 0xFF
	}
	frame.Update(0, 0, w, h, base, w*4)
	frame.SetDisplayLevels(DisplayLevelsClean)
	frame.Present(presenterFunc{resize: func(int, int) {}, update: func(int, int, int, int, []byte, int) {}})

	// 仅提交一个位于斜纹内部的 4x4 微小脏矩形更新
	patch := make([]byte, 4*4*4)
	for i := 0; i < len(patch); i += 4 {
		patch[i], patch[i+1], patch[i+2], patch[i+3] = 223, 212, 223, 0xFF
	}
	frame.Update(20, 4, 4, 4, patch, 16)

	var updated []byte
	var upRect Rect
	frame.Present(presenterFunc{
		resize: func(int, int) {},
		update: func(x, y, rw, rh int, pix []byte, _ int) {
			upRect = Rect{x, y, rw, rh}
			updated = append([]byte(nil), pix[:rw*rh*4]...)
		},
	})
	if upRect.Width <= 4 {
		t.Fatalf("expected expanded dirty rect for seamless surface clean, got %+v", upRect)
	}
	cx := (22 - upRect.X)
	cy := (5 - upRect.Y)
	at := (cy*upRect.Width + cx) * 4
	if updated[at] != 231 || updated[at+1] != 220 || updated[at+2] != 231 {
		t.Fatalf("small dirty rect left seam pixel (%d,%d,%d)", updated[at], updated[at+1], updated[at+2])
	}
}

func BenchmarkDisplayLevelsClean1080p(b *testing.B) {
	const w, h = 1920, 1080
	pix := make([]byte, w*h*4)
	for i := 0; i < len(pix); i += 4 {
		pix[i], pix[i+1], pix[i+2], pix[i+3] = 231, 220, 231, 0xFF
	}
	b.SetBytes(int64(len(pix)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		DisplayLevelsClean.ApplyBGRA(pix, w, h, w*4)
	}
}
