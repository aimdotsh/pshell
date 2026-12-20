// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"context"
	"encoding/json"
	"image"
	"time"

	"pshell/internal/desktop"
)

func desktopClickVerification(result string) string {
	var click desktopOCRClickResult
	if json.Unmarshal([]byte(result), &click) != nil {
		return ""
	}
	return click.Verification
}

type desktopClickEvidence struct {
	frame desktopInspection
	area  image.Rectangle
	hash  [32]byte
}

func captureDesktopClickEvidence(frame aiDesktopFrame, point image.Point) desktopClickEvidence {
	size := image.Pt(frame.width, frame.height)
	const radius = 48
	area := image.Rect(point.X-radius, point.Y-radius, point.X+radius+1, point.Y+radius+1).Intersect(image.Rectangle{Max: size})
	return desktopClickEvidence{frame: desktopInspection{view: frame.view, size: size}, area: area, hash: desktopRegionDigest(frame, area)}
}

const (
	defaultDesktopClickVerifyTimeout = 350 * time.Millisecond
	nestedDesktopClickVerifyTimeout  = 1100 * time.Millisecond
)

// verifyDesktopClick checks pixels around a click locally. A change is only
// evidence of a visual response. The intended outcome still needs verification.
func (b *aiBackend) verifyDesktopClick(ctx context.Context, session string, remote desktop.Session, before desktopClickEvidence, nested bool) desktopOCRClickResult {
	result := desktopOCRClickResult{Dispatched: true, Verification: "unconfirmed", Detail: "No local visual response was verified. Inspect the current state before repeating the action."}
	timeout := defaultDesktopClickVerifyTimeout
	pollInterval := 90 * time.Millisecond
	if nested {
		timeout = nestedDesktopClickVerifyTimeout
		pollInterval = 110 * time.Millisecond
	}
	verify, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if waitForDesktopInput(verify, remote) != nil {
		return result
	}
	for verify.Err() == nil {
		changed := false
		err := b.withDesktopFrame(verify, session, func(frame aiDesktopFrame) error {
			if !before.frame.matches(frame) {
				return errDesktopRefStale
			}
			changed = desktopRegionDigest(frame, before.area) != before.hash
			return nil
		})
		if err != nil {
			break
		}
		if changed {
			result.Verification = "screen_changed"
			result.Detail = "Pixels near the click changed. Use desktop_inspect to verify the intended result."
			break
		}
		if sleepWithContext(verify, pollInterval) != nil {
			break
		}
	}
	return result
}
