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

var errDesktopCropStale = errors.New("desktop crop is stale or changed; inspect again before clicking")

type desktopCrop struct {
	ref    string
	frame  desktopInspection
	bounds image.Rectangle
	digest [32]byte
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
	delete(b.crops, session)
}

func (b *aiBackend) DesktopCrop(ctx context.Context, args tools.DesktopInspectArgs) (out gate.DesktopCrop, err error) {
	b.ocrMu.Lock()
	defer b.ocrMu.Unlock()
	delete(b.crops, args.Session)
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
		ref := rand.Text()
		if b.crops == nil {
			b.crops = make(map[string]desktopCrop)
		}
		b.crops[args.Session] = desktopCrop{
			ref: ref, bounds: bounds, digest: desktopRegionDigest(frame, bounds),
			frame: desktopInspection{view: frame.view, size: image.Pt(frame.width, frame.height)},
		}
		out = gate.DesktopCrop{Ref: ref, Image: llm.Image{MediaType: llm.ImageJPEG, Data: encoded.JPEG}}
		return nil
	})
	return out, err
}

func (b *aiBackend) DesktopCropClick(ctx context.Context, args tools.DesktopMouseArgs) (string, error) {
	b.ocrMu.Lock()
	defer b.ocrMu.Unlock()
	crop, ok := b.crops[args.Session]
	if !ok || crop.ref != args.CropRef {
		return "", errDesktopCropStale
	}
	local := image.Pt(args.X, args.Y)
	if !args.HasTarget || !local.In(image.Rectangle{Max: crop.bounds.Size()}) {
		return "", errors.New("click coordinates must be inside the approved image")
	}
	delete(b.crops, args.Session)
	delete(b.inspections, args.Session)
	point := crop.bounds.Min.Add(local)
	var dispatchError error
	err := b.withDesktopFrame(ctx, args.Session, func(frame aiDesktopFrame) error {
		if !crop.frame.matches(frame) || desktopRegionDigest(frame, crop.bounds) != crop.digest {
			return errDesktopCropStale
		}
		if w, h := frame.remote.Size(); image.Pt(w, h) != crop.frame.size {
			return errDesktopCropStale
		}
		dispatchError = clickOnce(ctx, frame.remote, point.X, point.Y, desktop.ButtonLeft)
		return nil
	})
	if err != nil {
		return "", err
	}
	if dispatchError != nil {
		return desktopOCRClickResult{Verification: "dispatch_uncertain", Detail: "Click may have been sent. Inspect before another action."}.text(), nil
	}
	b.noteDesktopPointer(ctx, args.Session, crop.frame.view, point.X, point.Y, 0)
	return desktopOCRClickResult{Dispatched: true, Verification: "not_requested", Detail: "Inspect the new desktop state before another action."}.text(), nil
}
