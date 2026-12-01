// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package gate

import (
	"context"
	"fmt"

	"pshell/internal/ai/tools"
)

type DesktopOCRBackend interface {
	DesktopInspect(context.Context, tools.DesktopInspectArgs) (string, error)
	DesktopRefLabel(context.Context, tools.DesktopClickArgs) (string, error)
	DesktopClick(context.Context, tools.DesktopClickArgs) (string, error)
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
