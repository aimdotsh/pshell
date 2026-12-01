// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package gate

import (
	"context"
	"encoding/json"
	"fmt"

	"pshell/internal/ai/llm"
	"pshell/internal/ai/tools"
)

type DesktopOCRBackend interface {
	DesktopInspect(context.Context, tools.DesktopInspectArgs) (string, error)
	DesktopRefLabel(context.Context, tools.DesktopClickArgs) (string, error)
	DesktopClick(context.Context, tools.DesktopClickArgs) (string, error)
}

type DesktopCropBackend interface {
	DesktopCrop(context.Context, tools.DesktopInspectArgs) (DesktopCrop, error)
	DesktopCropClick(context.Context, tools.DesktopMouseArgs) (string, error)
}

type DesktopCrop struct {
	Ref   string
	Image llm.Image
}

func (g Gate) runDesktopCrop(ctx context.Context, raw []byte) Result {
	backend, ok := g.Backend.(DesktopCropBackend)
	if !g.DesktopOCR || !ok {
		return Result{Text: "local OCR crop is unavailable for this request", IsError: true, Denied: true}
	}
	args, err := tools.DecodeDesktopInspect(raw)
	if err != nil {
		return failure(err)
	}
	if args.Region == nil {
		return Result{Text: "desktop_crop requires a specific region", IsError: true}
	}
	if args.Session, err = g.targetSession(args.Session); err != nil {
		return failure(err)
	}
	if g.desktopImageNeedsOCR(args.Session) {
		return desktopReadBeforeAnotherImage()
	}
	r := args.Region
	data := fmt.Sprintf("images of this specific region (%d × %d pixels at %d, %d)", r.Width, r.Height, r.X, r.Y)
	if denied := g.approveDesktopSharing(ctx, args.Session, tools.NameDesktopCrop, data); denied != nil {
		return *denied
	}
	crop, err := backend.DesktopCrop(ctx, args)
	if err != nil {
		return failure(err)
	}
	g.requireDesktopOCR(args.Session, true)
	meta := struct {
		Ref    string               `json:"crop_ref"`
		Region *tools.DesktopRegion `json:"region"`
		Note   string               `json:"coordinate_note"`
	}{crop.Ref, r, "Click with desktop_mouse using crop_ref and x/y relative to this image's top-left corner. Return to desktop_inspect before requesting another image."}
	structured, _ := json.Marshal(meta)
	return Result{Text: string(structured), Structured: structured, Images: []llm.Image{crop.Image}}
}

func (g Gate) runDesktopCropClick(ctx context.Context, args tools.DesktopMouseArgs) Result {
	backend, ok := g.Backend.(DesktopCropBackend)
	if !ok {
		return Result{Text: "local OCR crop click is unavailable for this request", IsError: true, Denied: true}
	}
	assessment := ClassifyDesktopMouse(args)
	summary := fmt.Sprintf("Click approved remote desktop image at (%d, %d)", args.X, args.Y)
	if denied := g.ask(ctx, tools.NameDesktopMouse, tools.Exec, args.Session, summary, assessment); denied != nil {
		return *denied
	}
	result, err := backend.DesktopCropClick(ctx, args)
	if err != nil {
		return failure(err)
	}
	return Result{Text: result}
}

func (g Gate) runDesktopOCR(ctx context.Context, name string, raw []byte) Result {
	backend, ok := g.Backend.(DesktopOCRBackend)
	if !g.DesktopOCR || !ok {
		return Result{Text: "local desktop OCR is unavailable for this request", IsError: true}
	}

	if name == tools.NameDesktopInspect {
		args, err := tools.DecodeDesktopInspect(raw)
		if err != nil {
			return failure(err)
		}
		if args.Session, err = g.targetSession(args.Session); err != nil {
			return failure(err)
		}
		if denied := g.approveDesktopDisclosure(ctx, args.Session); denied != nil {
			return *denied
		}
		out, err := backend.DesktopInspect(ctx, args)
		if err != nil {
			return failure(err)
		}
		g.requireDesktopOCR(args.Session, false)
		return Result{Text: out}
	}

	args, err := tools.DecodeDesktopClick(raw)
	if err != nil {
		return failure(err)
	}
	if args.Session, err = g.targetSession(args.Session); err != nil {
		return failure(err)
	}
	label, err := backend.DesktopRefLabel(ctx, args)
	if err != nil {
		return failure(err)
	}
	assessment := ClassifyDesktopMouse(tools.DesktopMouseArgs{Action: tools.MouseClick})
	if denied := g.ask(ctx, name, tools.Exec, args.Session, fmt.Sprintf("Click remote desktop text %q", label), assessment); denied != nil {
		return *denied
	}
	out, err := backend.DesktopClick(ctx, args)
	if err != nil {
		return failure(err)
	}
	return Result{Text: out}
}
