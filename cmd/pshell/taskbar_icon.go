// Modified for pshell in 2026 under the Apache License, Version 2.0.

package main

import (
	"image"
	"image/draw"

	"github.com/vivaui/viva/app"
)

// windowsTaskbarIcon trims the background around the logo so the mark and
// wordmark take up more pixels when Windows draws the taskbar button.
func windowsTaskbarIcon(icon app.WindowIcon) app.WindowIcon {
	if icon.Size < 12 || icon.Size > 1024 || len(icon.RGBA) != icon.Size*icon.Size*4 {
		return icon
	}
	source := &image.NRGBA{
		Pix: icon.RGBA, Stride: icon.Size * 4, Rect: image.Rect(0, 0, icon.Size, icon.Size),
	}
	inset := icon.Size / 12
	side := icon.Size - 2*inset
	cropped := image.NewNRGBA(image.Rect(0, 0, side, side))
	// The wordmark reaches farther right after the optical centering. Bias
	// this tight crop so the letters also have a margin in a 16 px frame.
	draw.Draw(cropped, cropped.Bounds(), source, image.Pt(icon.Size/8, inset), draw.Src)
	return app.WindowIcon{Size: side, RGBA: cropped.Pix}
}
