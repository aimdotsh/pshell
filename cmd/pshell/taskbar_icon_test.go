package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/tools/winpkg"
	"pshell/internal/workbench"
)

func TestDesktopTaskbarIconFillsMoreOfSmallFrames(t *testing.T) {
	source := workbench.AppIcon()
	original := taskbarIconFrames(t, source)
	expanded := taskbarIconFrames(t, windowsTaskbarIcon(source))
	for _, size := range []int{16, 24, 32, 48} {
		before, after := taskbarArtworkBounds(original[size]), taskbarArtworkBounds(expanded[size])
		if after.Dx() <= before.Dx() || after.Dy() <= before.Dy() {
			t.Errorf("%d px: enlarged artwork bounds %v did not grow from %v", size, after, before)
		}
		interior := image.Rect(1, 1, size-1, size-1)
		if !after.In(interior) {
			t.Errorf("%d px: artwork reaches the edge of the icon: %v", size, after)
		}
	}
}

func taskbarIconFrames(t *testing.T, icon app.WindowIcon) map[int]image.Image {
	t.Helper()
	source := &image.NRGBA{
		Pix: icon.RGBA, Stride: icon.Size * 4, Rect: image.Rect(0, 0, icon.Size, icon.Size),
	}
	data, _, err := winpkg.EncodeICO(source)
	if err != nil {
		t.Fatal(err)
	}
	frames := make(map[int]image.Image)
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	for i := range count {
		entry := data[6+i*16:]
		size := int(entry[0])
		if size == 0 || size > 48 {
			continue
		}
		length := binary.LittleEndian.Uint32(entry[8:12])
		offset := binary.LittleEndian.Uint32(entry[12:16])
		frame, err := png.Decode(bytes.NewReader(data[offset : offset+length]))
		if err != nil {
			t.Fatal(err)
		}
		frames[size] = frame
	}
	return frames
}

func taskbarArtworkBounds(frame image.Image) (mark image.Rectangle) {
	for y := frame.Bounds().Min.Y; y < frame.Bounds().Max.Y; y++ {
		for x := frame.Bounds().Min.X; x < frame.Bounds().Max.X; x++ {
			r, g, b, a := frame.At(x, y).RGBA()
			if a >= 0x8000 && max(r, g, b) >= 0x6000 {
				mark = mark.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return mark
}
