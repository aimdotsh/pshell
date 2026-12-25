// Adapted for pshell from Motty 0cfd8f78 under the Apache License, Version 2.0.

package rdp

import (
	"os"
	"testing"
)

// The platform decoder is the part of the H.264 path the graphics handler
// cannot fake: this proves that an access unit from the wire becomes an RGBA
// picture of the stream's size. It is skipped on a machine without a decoder,
// where the session correctly advertises no AVC at all.
func TestH264DecoderDecodesAPicture(t *testing.T) {
	if !h264Supported() {
		t.Skip("no hardware H.264 decoder on this machine")
	}
	stream, err := os.ReadFile("testdata/idr.h264")
	if err != nil {
		t.Fatal(err)
	}
	decoder, err := newH264Decoder()
	if err != nil {
		t.Fatal(err)
	}
	defer decoder.Close()
	// A remote desktop sends few access units while the screen is idle, so a
	// decoder that holds pictures back leaves the last ones unseen: the first
	// unit must already come out.
	pix, stride, width, height, err := decoder.Decode(stream)
	if err != nil {
		t.Fatal(err)
	}
	if pix == nil {
		t.Fatal("the decoder produced no picture for the first access unit")
	}
	if width != 64 || height != 64 {
		t.Fatalf("picture = %dx%d, want 64x64", width, height)
	}
	if stride < width*4 || len(pix) < stride*height {
		t.Fatalf("picture buffer = %d bytes, stride %d, want at least %d", len(pix), stride, stride*height)
	}
	if pix[3] != 0xFF {
		t.Fatalf("first pixel alpha = %d, want 255", pix[3])
	}
}

// The picture is the platform decoder's own memory, handed out without a copy
// and given back at the next Decode: a long run must keep producing pictures
// instead of starving the decoder of frames.
func TestH264DecoderKeepsDecodingWhileHoldingItsPicture(t *testing.T) {
	if !h264Supported() {
		t.Skip("no hardware H.264 decoder on this machine")
	}
	stream, err := os.ReadFile("testdata/idr.h264")
	if err != nil {
		t.Fatal(err)
	}
	decoder, err := newH264Decoder()
	if err != nil {
		t.Fatal(err)
	}
	pictures := 0
	for range 300 {
		pix, _, _, _, err := decoder.Decode(stream)
		if err != nil {
			t.Fatal(err)
		}
		if pix != nil {
			pictures++
		}
	}
	decoder.Close()
	if pictures < 100 {
		t.Fatalf("only %d pictures out of 300 access units", pictures)
	}
}

func BenchmarkH264DecodeIDR(b *testing.B) {
	if !h264Supported() {
		b.Skip("platform decoder unavailable")
	}
	stream, err := os.ReadFile("testdata/idr.h264")
	if err != nil {
		b.Fatal(err)
	}
	dec, err := newH264Decoder()
	if err != nil {
		b.Fatal(err)
	}
	defer dec.Close()
	b.ReportAllocs()
	for b.Loop() {
		pixels, _, _, _, err := dec.Decode(stream)
		if err != nil || len(pixels) == 0 {
			b.Fatalf("no picture: %v", err)
		}
	}
}

// 验证 AVC444 所需的 NV12 平面输出以及同一解码器在 RGBA 与 NV12 之间的动态重开切换。
func TestH264DecoderDecodesNV12ForAVC444(t *testing.T) {
	if !h264Supported() {
		t.Skip("no hardware H.264 decoder on this machine")
	}
	stream, err := os.ReadFile("testdata/idr.h264")
	if err != nil {
		t.Fatal(err)
	}
	decoder, err := newH264Decoder()
	if err != nil {
		t.Fatal(err)
	}
	defer decoder.Close()

	pix, _, width, height, err := decoder.Decode(stream)
	if err != nil || pix == nil || width != 64 || height != 64 {
		t.Fatalf("RGBA decode = %d bytes, %dx%d, err %v", len(pix), width, height, err)
	}
	picture, ok, err := decoder.DecodeYUV420(stream)
	if err != nil {
		t.Fatal(err)
	}
	if !ok || picture.Width <= 0 || picture.Height <= 0 {
		t.Fatalf("NV12 decode ok=%v size=%dx%d", ok, picture.Width, picture.Height)
	}
	uvRows := picture.Height/2 + picture.Height%2
	if picture.YStride < picture.Width || picture.UVStride < (picture.Width/2+picture.Width%2)*2 ||
		len(picture.Y) < picture.YStride*picture.Height || len(picture.UV) < picture.UVStride*uvRows {
		t.Fatalf("NV12 planes: %dx%d stride %d uv %d, Y %d UV %d",
			picture.Width, picture.Height, picture.YStride, picture.UVStride, len(picture.Y), len(picture.UV))
	}
	pix, _, _, _, err = decoder.Decode(stream)
	if err != nil || pix == nil {
		t.Fatalf("RGBA decode after NV12 = %d bytes, err %v", len(pix), err)
	}
}
