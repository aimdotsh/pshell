// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"context"
	"crypto/rand"
	"errors"
	"image"

	"pshell/internal/ai/gate"
	"pshell/internal/ai/llm"
	"pshell/internal/ai/tools"
	"pshell/internal/desktop"
)

var _ gate.DesktopCropBackend = (*aiBackend)(nil)

var errDesktopImageStale = errors.New("desktop image is stale or the target has changed; inspect again before clicking")

const desktopTargetTileSize = 64

type desktopImageTarget struct {
	ref       string
	frame     desktopInspection
	bounds    image.Rectangle
	imageSize image.Point
	digest    [32]byte
	tiles     [][32]byte
}

func desktopRegionBounds(frame aiDesktopFrame, region *tools.DesktopRegion) (image.Rectangle, error) {
	if frame.width <= 0 || frame.height <= 0 || len(frame.bgra) != frame.width*frame.height*4 {
		return image.Rectangle{}, desktop.ErrNoScreen
	}
	full := image.Rect(0, 0, frame.width, frame.height)
	if region == nil {
		return full, nil
	}
	bounds := image.Rect(region.X, region.Y, region.X+region.Width, region.Y+region.Height)
	if bounds.Empty() || !bounds.In(full) {
		return image.Rectangle{}, errors.New("region must fit inside the remote desktop in native pixels")
	}
	return bounds, nil
}

func copyDesktopRegion(frame aiDesktopFrame, bounds image.Rectangle) []byte {
	stride := bounds.Dx() * 4
	pixels := make([]byte, stride*bounds.Dy())
	for row := range bounds.Dy() {
		start := ((bounds.Min.Y+row)*frame.width + bounds.Min.X) * 4
		copy(pixels[row*stride:(row+1)*stride], frame.bgra[start:start+stride])
	}
	return pixels
}

func (b *aiBackend) clearDesktopTargets(session string) {
	b.ocrMu.Lock()
	defer b.ocrMu.Unlock()
	delete(b.inspections, session)
	delete(b.desktopImages, session)
}

// rememberDesktopImage holds fingerprints instead of the pixels of the approved image.
// A full-screen image checks the target tile so unrelated animation need not block a click.
// The caller holds ocrMu.
func (b *aiBackend) rememberDesktopImage(session string, frame aiDesktopFrame, bounds image.Rectangle, size image.Point, full bool) string {
	target := desktopImageTarget{
		ref: rand.Text(), bounds: bounds, imageSize: size,
		frame: desktopInspection{sessionID: frame.id, view: frame.view, size: image.Pt(frame.width, frame.height)},
	}
	if full {
		for y := bounds.Min.Y; y < bounds.Max.Y; y += desktopTargetTileSize {
			for x := bounds.Min.X; x < bounds.Max.X; x += desktopTargetTileSize {
				tile := image.Rect(x, y, x+desktopTargetTileSize, y+desktopTargetTileSize).Intersect(bounds)
				target.tiles = append(target.tiles, desktopRegionDigest(frame, tile))
			}
		}
	} else {
		target.digest = desktopRegionDigest(frame, bounds)
	}
	if b.desktopImages == nil {
		b.desktopImages = make(map[string]desktopImageTarget)
	}
	b.desktopImages[session] = target
	return target.ref
}

func (target desktopImageTarget) unchanged(frame aiDesktopFrame, point image.Point) bool {
	if !target.frame.matches(frame) {
		return false
	}
	if len(target.tiles) == 0 {
		return desktopRegionDigest(frame, target.bounds) == target.digest
	}
	relative := point.Sub(target.bounds.Min)
	col, row := relative.X/desktopTargetTileSize, relative.Y/desktopTargetTileSize
	cols := (target.bounds.Dx() + desktopTargetTileSize - 1) / desktopTargetTileSize
	x, y := target.bounds.Min.X+col*desktopTargetTileSize, target.bounds.Min.Y+row*desktopTargetTileSize
	tile := image.Rect(x, y, x+desktopTargetTileSize, y+desktopTargetTileSize).Intersect(target.bounds)
	return desktopRegionDigest(frame, tile) == target.tiles[row*cols+col]
}

func (b *aiBackend) DesktopCrop(ctx context.Context, args tools.DesktopInspectArgs) (out gate.DesktopCrop, err error) {
	b.ocrMu.Lock()
	defer b.ocrMu.Unlock()
	delete(b.desktopImages, args.Session)
	err = b.withDesktopFrame(ctx, args.Session, func(frame aiDesktopFrame) error {
		bounds, err := desktopRegionBounds(frame, args.Region)
		if err != nil {
			return err
		}
		w, h := bounds.Dx(), bounds.Dy()
		if w > tools.MaxDesktopCropWidth || h > tools.MaxDesktopCropHeight || w*h > frame.width*frame.height/2 {
			return errors.New("choose a smaller region around the intended control; an approved crop must cover at most half the desktop")
		}
		pixels := copyDesktopRegion(frame, bounds)
		encoded, err := desktop.EncodeScreenshotJPEG(w, h, pixels, max(w, h), desktop.DefaultScreenshotJPEGQuality)
		if err != nil {
			return err
		}
		ref := b.rememberDesktopImage(args.Session, frame, bounds, image.Pt(encoded.ImageWidth, encoded.ImageHeight), false)
		out = gate.DesktopCrop{Ref: ref, Image: llm.Image{MediaType: llm.ImageJPEG, Data: encoded.JPEG}}
		return nil
	})
	return out, err
}

func (b *aiBackend) DesktopCropClick(ctx context.Context, args tools.DesktopMouseArgs) (string, error) {
	b.ocrMu.Lock()
	defer b.ocrMu.Unlock()
	target, ok := b.desktopImages[args.Session]
	if !ok || target.ref != args.CropRef {
		return "", errDesktopImageStale
	}
	local := image.Pt(args.X, args.Y)
	if !args.HasTarget || !local.In(image.Rectangle{Max: target.imageSize}) {
		return "", errors.New("click coordinates must be inside the approved image")
	}
	delete(b.desktopImages, args.Session)
	delete(b.inspections, args.Session)
	x, y := desktop.ScalePointToDesktop(local.X, local.Y, target.imageSize.X, target.imageSize.Y, target.bounds.Dx(), target.bounds.Dy())
	point := target.bounds.Min.Add(image.Pt(x, y))
	var dispatchError error
	var evidence desktopClickEvidence
	var remote desktop.Session
	err := b.withDesktopFrame(ctx, args.Session, func(frame aiDesktopFrame) error {
		if !target.unchanged(frame, point) {
			return errDesktopImageStale
		}
		if w, h := frame.remote.Size(); image.Pt(w, h) != target.frame.size {
			return errDesktopImageStale
		}
		remote = frame.remote
		evidence = captureDesktopClickEvidence(frame, point)
		dispatchError = clickOnce(ctx, remote, point.X, point.Y, desktop.ButtonLeft)
		return nil
	})
	if err != nil {
		return "", err
	}
	if dispatchError != nil {
		return desktopOCRClickResult{Verification: "dispatch_uncertain", Detail: "Click may have been sent. Inspect before another action."}.text(), nil
	}
	b.noteDesktopPointer(ctx, args.Session, target.frame.view, point.X, point.Y, 0)
	return b.verifyDesktopClick(ctx, args.Session, remote, evidence, b.isNestedDesktop(target.frame.sessionID)).text(), nil
}
