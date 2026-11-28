// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package desktop

import (
	"bytes"
	"image/jpeg"
	"testing"
)

func TestEncodeScreenshotJPEGAndCoordinateScaling(t *testing.T) {
	const srcW, srcH = 2560, 1440
	bgra := make([]byte, srcW*srcH*4)
	for y := 0; y < srcH; y++ {
		for x := 0; x < srcW; x++ {
			at := (y*srcW + x) * 4
			// 左上象限填充纯红，右下象限填充纯蓝，验证 BGRA -> RGBA 通道转换正确。
			if x < srcW/2 && y < srcH/2 {
				bgra[at], bgra[at+1], bgra[at+2], bgra[at+3] = 0, 0, 240, 255
			} else {
				bgra[at], bgra[at+1], bgra[at+2], bgra[at+3] = 240, 20, 0, 255
			}
		}
	}

	shot, err := EncodeScreenshotJPEG(srcW, srcH, bgra, 1280, 85)
	if err != nil {
		t.Fatalf("EncodeScreenshotJPEG failed: %v", err)
	}
	if shot.ImageWidth != 1280 || shot.ImageHeight != 720 {
		t.Fatalf("unexpected scaled dimensions: %dx%d", shot.ImageWidth, shot.ImageHeight)
	}
	if shot.DesktopWidth != srcW || shot.DesktopHeight != srcH {
		t.Fatalf("unexpected desktop dimensions: %dx%d", shot.DesktopWidth, shot.DesktopHeight)
	}

	decoded, err := jpeg.Decode(bytes.NewReader(shot.JPEG))
	if err != nil {
		t.Fatalf("jpeg decode failed: %v", err)
	}
	r, _, b, _ := decoded.At(100, 100).RGBA()
	if r <= b {
		t.Fatalf("expected red channel > blue channel at top-left, got R=%d B=%d", r>>8, b>>8)
	}

	// 验证缩放图像坐标精确还原到 2560x1440 桌面像素坐标。
	rx, ry := ScalePointToDesktop(640, 360, 1280, 720, 2560, 1440)
	if rx < 1280 || rx > 1281 || ry < 720 || ry > 721 {
		t.Fatalf("unexpected mapped center coordinate: (%d, %d)", rx, ry)
	}
	// 验证边界钳制。
	rx0, ry0 := ScalePointToDesktop(0, 0, 1280, 720, 2560, 1440)
	if rx0 != 1 || ry0 != 1 {
		t.Fatalf("unexpected mapped origin coordinate: (%d, %d)", rx0, ry0)
	}
	rxMax, ryMax := ScalePointToDesktop(9999, 9999, 1280, 720, 2560, 1440)
	if rxMax != 2559 || ryMax != 1439 {
		t.Fatalf("unexpected clamped max coordinate: (%d, %d)", rxMax, ryMax)
	}
}

func TestFrameCaptureBGRARespectsDisplayLevels(t *testing.T) {
	frame := NewFrame(nil)
	frame.Resize(4, 4)
	// 填入高亮度浅灰像素 (245, 245, 245)。
	frame.Fill(0, 0, 4, 4, 245, 245, 245)
	frame.SetDisplayLevels(DisplayLevelsStudio)

	w, h, pix, err := frame.CaptureBGRA()
	if err != nil {
		t.Fatalf("CaptureBGRA failed: %v", err)
	}
	if w != 4 || h != 4 || len(pix) != 64 {
		t.Fatalf("unexpected capture size: %dx%d (%d bytes)", w, h, len(pix))
	}
	if pix[0] != 255 || pix[1] != 255 || pix[2] != 255 {
		t.Fatalf("expected studio levels pixel to be clamped to white (255), got (%d,%d,%d)", pix[0], pix[1], pix[2])
	}
}
