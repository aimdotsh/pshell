// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"strings"
	"time"
	"unicode/utf8"

	"pshell/internal/ai/gate"
	"pshell/internal/ai/tools"
	"pshell/internal/desktop"
	"pshell/internal/desktop/ocr"
)

const (
	desktopOCRMinConfidence       = 0.50
	desktopOCRMaxLabels           = 80
	desktopOCRMaxTextRunes        = 160
	desktopOCRVerifyTimeout       = 2 * time.Second
	nestedDesktopOCRVerifyTimeout = 3500 * time.Millisecond
)

var errDesktopRefStale = errors.New("desktop text target is stale, moved or ambiguous; inspect the active session again")

var _ gate.DesktopOCRBackend = (*aiBackend)(nil)

type desktopInspection struct {
	sessionID uint32
	view      *desktopView
	size      image.Point
	region    *tools.DesktopRegion
	refs      map[string]ocr.Text
}

// detectNestedDesktopText 根据本地 OCR 识别出的窗口标题或全屏连接栏特征判断当前画面是否运行着嵌套的 mstsc / 远程桌面会话。
func detectNestedDesktopText(lines []ocr.Text) bool {
	for _, line := range lines {
		if line.Confidence < desktopOCRMinConfidence {
			continue
		}
		normalized := strings.ToLower(strings.Join(strings.Fields(line.Value), " "))
		if normalized == "" {
			continue
		}
		if strings.Contains(normalized, "远程桌面连接") ||
			strings.Contains(normalized, "remote desktop connection") ||
			strings.Contains(normalized, "- 远程桌面") ||
			strings.Contains(normalized, "- remote desktop") ||
			normalized == "mstsc" ||
			strings.Contains(normalized, "mstsc.exe") {
			return true
		}
	}
	return false
}

type desktopOCRLabel struct {
	Ref  string `json:"ref"`
	Text string `json:"text"`
	Box  [4]int `json:"box"`
}

type desktopOCRClickResult struct {
	Dispatched   bool   `json:"dispatched,omitempty"`
	Verification string `json:"verification"`
	Detail       string `json:"detail,omitempty"`
}

func (result desktopOCRClickResult) text() string {
	data, _ := json.Marshal(result)
	return string(data)
}

func (b *aiBackend) readDesktopText(ctx context.Context, session string, region *tools.DesktopRegion, use func(aiDesktopFrame, []ocr.Text) error) error {
	return b.withDesktopFrame(ctx, session, func(frame aiDesktopFrame) error {
		bounds, err := desktopRegionBounds(frame, region)
		if err != nil {
			return err
		}
		pixels := frame.bgra
		if region != nil {
			pixels = copyDesktopRegion(frame, bounds)
		}
		text, err := ocr.Recognize(ctx, bounds.Dx(), bounds.Dy(), pixels)
		if err != nil {
			return err
		}
		for i := range text {
			text[i].Bounds = text[i].Bounds.Add(bounds.Min)
		}
		return use(frame, text)
	})
}

func (b *aiBackend) DesktopInspect(ctx context.Context, args tools.DesktopInspectArgs) (string, error) {
	b.ocrMu.Lock()
	defer b.ocrMu.Unlock()
	delete(b.inspections, args.Session)
	delete(b.desktopImages, args.Session)
	if args.WaitMS > 0 {
		if err := sleepWithContext(ctx, time.Duration(args.WaitMS)*time.Millisecond); err != nil {
			return "", err
		}
	}
	var labels []desktopOCRLabel
	err := b.readDesktopText(ctx, args.Session, args.Region, func(frame aiDesktopFrame, text []ocr.Text) error {
		if detectNestedDesktopText(text) {
			b.setNestedDesktop(frame.id, true)
		} else if args.Region == nil {
			b.setNestedDesktop(frame.id, false)
		}
		inspection := desktopInspection{sessionID: frame.id, view: frame.view, size: image.Pt(frame.width, frame.height), region: args.Region, refs: make(map[string]ocr.Text)}
		prefix := rand.Text()
		labels = make([]desktopOCRLabel, 0, min(desktopOCRMaxLabels, len(text)))
		for _, line := range text {
			if strings.TrimSpace(line.Value) == "" || line.Confidence < desktopOCRMinConfidence || utf8.RuneCountInString(line.Value) > desktopOCRMaxTextRunes {
				continue
			}
			ref := fmt.Sprintf("%s-%d", prefix, len(labels)+1)
			inspection.refs[ref] = line
			r := line.Bounds
			labels = append(labels, desktopOCRLabel{Ref: ref, Text: line.Value, Box: [4]int{r.Min.X, r.Min.Y, r.Dx(), r.Dy()}})
			if len(labels) == desktopOCRMaxLabels {
				break
			}
		}
		if b.inspections == nil {
			b.inspections = make(map[string]desktopInspection)
		}
		b.inspections[args.Session] = inspection
		return nil
	})
	if err != nil {
		return "", err
	}
	data, _ := json.Marshal(labels)
	return string(data), nil
}

func (b *aiBackend) DesktopRefLabel(ctx context.Context, args tools.DesktopClickArgs) (string, error) {
	b.ocrMu.Lock()
	defer b.ocrMu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	label, ok := b.inspections[args.Session].refs[args.Ref]
	if !ok {
		return "", errDesktopRefStale
	}
	return label.Value, nil
}

func sameDesktopText(a, b string) bool {
	return strings.EqualFold(strings.Join(strings.Fields(a), " "), strings.Join(strings.Fields(b), " "))
}

func desktopExpectedText(lines []ocr.Text, expected string) bool {
	for _, line := range lines {
		if line.Confidence >= desktopOCRMinConfidence && sameDesktopText(line.Value, expected) {
			return true
		}
	}
	return false
}

func matchDesktopLabel(target ocr.Text, lines []ocr.Text) (image.Rectangle, bool) {
	const tolerance = 4
	var found image.Rectangle
	for _, line := range lines {
		if line.Confidence < desktopOCRMinConfidence || !sameDesktopText(line.Value, target.Value) {
			continue
		}
		if !line.Bounds.In(target.Bounds.Inset(-tolerance)) || !target.Bounds.In(line.Bounds.Inset(-tolerance)) {
			continue
		}
		if !found.Empty() {
			return image.Rectangle{}, false
		}
		found = line.Bounds
	}
	return found, !found.Empty()
}

func desktopRegionDigest(frame aiDesktopFrame, region image.Rectangle) [32]byte {
	hash := sha256.New()
	for y := region.Min.Y; y < region.Max.Y; y++ {
		left, right := (y*frame.width+region.Min.X)*4, (y*frame.width+region.Max.X)*4
		_, _ = hash.Write(frame.bgra[left:right])
	}
	var digest [32]byte
	copy(digest[:], hash.Sum(nil))
	return digest
}

func (inspection desktopInspection) matches(frame aiDesktopFrame) bool {
	return inspection.view == frame.view && inspection.size == image.Pt(frame.width, frame.height) &&
		len(frame.bgra) == frame.width*frame.height*4
}

func (b *aiBackend) DesktopClick(ctx context.Context, args tools.DesktopClickArgs) (string, error) {
	b.ocrMu.Lock()
	defer b.ocrMu.Unlock()
	inspection := b.inspections[args.Session]
	label, ok := inspection.refs[args.Ref]
	if !ok {
		return "", errDesktopRefStale
	}
	// Every attempt consumes this inspection. A later action needs fresh refs.
	delete(b.inspections, args.Session)
	delete(b.desktopImages, args.Session)

	var bounds, region image.Rectangle
	var digest [32]byte
	alreadyVisible := false
	err := b.readDesktopText(ctx, args.Session, inspection.region, func(frame aiDesktopFrame, text []ocr.Text) error {
		if !inspection.matches(frame) {
			return errDesktopRefStale
		}
		if bounds, ok = matchDesktopLabel(label, text); !ok {
			return errDesktopRefStale
		}
		region = bounds.Inset(-4).Intersect(image.Rectangle{Max: inspection.size})
		digest = desktopRegionDigest(frame, region)
		alreadyVisible = args.ExpectText != "" && desktopExpectedText(text, args.ExpectText)
		return waitForDesktopInput(ctx, frame.remote)
	})
	if err != nil {
		return "", err
	}
	if inspection.region != nil && args.ExpectText != "" && !alreadyVisible {
		err = b.readDesktopText(ctx, args.Session, nil, func(frame aiDesktopFrame, text []ocr.Text) error {
			if !inspection.matches(frame) {
				return errDesktopRefStale
			}
			alreadyVisible = desktopExpectedText(text, args.ExpectText)
			return nil
		})
		if err != nil {
			return "", err
		}
	}

	var remote desktop.Session
	var dispatchError error
	var evidence desktopClickEvidence
	point := bounds.Min.Add(image.Pt(bounds.Dx()/2, bounds.Dy()/2))
	err = b.withDesktopFrame(ctx, args.Session, func(frame aiDesktopFrame) error {
		if !inspection.matches(frame) || desktopRegionDigest(frame, region) != digest {
			return errDesktopRefStale
		}
		remote = frame.remote
		if w, h := remote.Size(); image.Pt(w, h) != inspection.size {
			return errDesktopRefStale
		}
		if args.ExpectText == "" {
			evidence = captureDesktopClickEvidence(frame, point)
		}
		dispatchError = clickOnce(ctx, remote, point.X, point.Y, desktop.ButtonLeft)
		return nil
	})
	if err != nil {
		return "", err
	}
	if dispatchError != nil {
		return desktopOCRClickResult{Verification: "dispatch_uncertain", Detail: "Click may have been sent. Inspect before another action."}.text(), nil
	}
	b.noteDesktopPointer(ctx, args.Session, inspection.view, point.X, point.Y, 0)
	nested := b.isNestedDesktop(inspection.sessionID)
	if args.ExpectText == "" {
		return b.verifyDesktopClick(ctx, args.Session, remote, evidence, nested).text(), nil
	}
	result := desktopOCRClickResult{Dispatched: true, Verification: "already_visible", Detail: "Expected text was visible before the click. Inspect the current state before repeating the action."}
	if !alreadyVisible {
		result.Verification = b.verifyDesktopText(ctx, args, inspection, remote, nested)
		result.Detail = ""
		if result.Verification != "confirmed" {
			result.Detail = "Expected text was not observed. Inspect the current state before repeating the action."
		}
	}
	return result.text(), nil
}

func (b *aiBackend) verifyDesktopText(ctx context.Context, args tools.DesktopClickArgs, inspection desktopInspection, remote desktop.Session, nested bool) string {
	timeout := desktopOCRVerifyTimeout
	if nested {
		timeout = nestedDesktopOCRVerifyTimeout
	}
	verify, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := waitForDesktopInput(verify, remote); err != nil {
		return "unconfirmed"
	}
	for verify.Err() == nil {
		found := false
		err := b.readDesktopText(verify, args.Session, nil, func(frame aiDesktopFrame, text []ocr.Text) error {
			if !inspection.matches(frame) {
				return errDesktopRefStale
			}
			found = desktopExpectedText(text, args.ExpectText)
			return nil
		})
		if err != nil {
			break
		}
		if found {
			return "confirmed"
		}
		if sleepWithContext(verify, 100*time.Millisecond) != nil {
			break
		}
	}
	return "unconfirmed"
}
