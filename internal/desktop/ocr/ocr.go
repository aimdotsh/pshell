// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

// Package ocr recognizes text in a decoded remote desktop frame on the client.
package ocr

import (
	"context"
	"errors"
	"image"
)

const maxFramePixels = 16 << 20

type Text struct {
	Value      string
	Bounds     image.Rectangle
	Confidence float64
}

func Recognize(ctx context.Context, width, height int, bgra []byte) ([]Text, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if width <= 0 || height <= 0 || width > maxFramePixels/height || len(bgra) != width*height*4 {
		return nil, errors.New("invalid or oversized remote desktop frame")
	}
	result, err := recognize(width, height, bgra)
	if err == nil {
		err = ctx.Err()
	}
	return result, err
}
