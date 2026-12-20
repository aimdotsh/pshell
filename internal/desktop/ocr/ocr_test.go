// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package ocr

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"strings"
	"testing"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

func TestCompactCJKSpaces(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{in: "远 程 桌 面 连 接", want: "远程桌面连接"},
		{in: "10.24.8.19 - 远 程 桌 面 连 接", want: "10.24.8.19 - 远程桌面连接"},
		{in: "Remote Desktop Connection", want: "Remote Desktop Connection"},
		{in: "确 定 OK", want: "确定 OK"},
		{in: "Windows 11 专 业 版", want: "Windows 11 专业版"},
	}
	for _, tc := range cases {
		if got := compactCJKSpaces(tc.in); got != tc.want {
			t.Fatalf("compactCJKSpaces(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestRecognizeValidationAndNativeEngine(t *testing.T) {
	t.Cleanup(Close)
	if _, err := Recognize(t.Context(), 0, 100, nil); err == nil {
		t.Fatal("expected error for invalid dimensions")
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Recognize(canceled, 10, 10, make([]byte, 400)); err == nil {
		t.Fatal("expected error for canceled context")
	}
	if !Available {
		return
	}

	fontData, err := opentype.Parse(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	face, err := opentype.NewFace(fontData, &opentype.FaceOptions{Size: 34, DPI: 72})
	if err != nil {
		t.Fatal(err)
	}
	defer face.Close()

	img := image.NewNRGBA(image.Rect(0, 0, 520, 180))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	drawer := font.Drawer{Dst: img, Src: image.NewUniform(color.Black), Face: face, Dot: fixed.P(48, 105)}
	drawer.DrawString("Connect Server")

	lines, err := Recognize(t.Context(), 520, 180, img.Pix)
	if err != nil {
		t.Fatalf("Recognize failed: %v", err)
	}
	found := false
	for _, line := range lines {
		if strings.EqualFold(strings.Join(strings.Fields(line.Value), " "), "Connect Server") {
			if line.Bounds.Empty() || line.Confidence < 0.5 {
				t.Fatalf("invalid line bounds or confidence: %+v", line)
			}
			found = true
		}
	}
	if !found {
		t.Fatalf("native OCR did not recognize 'Connect Server': got %+v", lines)
	}
}
