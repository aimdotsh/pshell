// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package desktop

import "testing"

func TestDisplayLevelsClampEndpointsAndPreserveMidtones(t *testing.T) {
	if !DisplayLevelsFull.Valid() || !DisplayLevelsSoft.Valid() || !DisplayLevelsStudio.Valid() || !DisplayLevelsHigh.Valid() {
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
