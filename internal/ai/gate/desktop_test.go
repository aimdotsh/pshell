// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package gate

import (
	"context"
	"errors"
	"strings"
	"testing"

	"pshell/internal/ai/llm"
	"pshell/internal/ai/risk"
	"pshell/internal/ai/tools"
)

type mockDesktopBackend struct {
	fakeBackend
	shots     int
	clicks    int
	keys      []string
	shotImg   llm.Image
	shotErr   error
	lastMouse tools.DesktopMouseArgs
	lastShot  tools.DesktopScreenshotArgs
}

func (m *mockDesktopBackend) DesktopScreenshot(_ context.Context, args tools.DesktopScreenshotArgs) (DesktopShot, error) {
	m.shots++
	m.lastShot = args
	return DesktopShot{
		Image:         m.shotImg,
		ImageWidth:    1280,
		ImageHeight:   720,
		DesktopWidth:  1920,
		DesktopHeight: 1080,
		Protocol:      "RDP",
	}, nil
}

func (m *mockDesktopBackend) DesktopMouse(_ context.Context, args tools.DesktopMouseArgs) (DesktopActionResult, error) {
	m.clicks++
	m.lastMouse = args
	if m.shotErr != nil {
		return DesktopActionResult{Summary: "clicked", ShotError: m.shotErr}, nil
	}
	return DesktopActionResult{
		Summary: "clicked",
		Shot: &DesktopShot{
			Image:         m.shotImg,
			ImageWidth:    1280,
			ImageHeight:   720,
			DesktopWidth:  1920,
			DesktopHeight: 1080,
			Protocol:      "RDP",
		},
	}, nil
}

func (m *mockDesktopBackend) DesktopKeyboard(_ context.Context, args tools.DesktopKeyboardArgs) (DesktopActionResult, error) {
	m.keys = append(m.keys, args.Key+args.Text)
	return DesktopActionResult{Summary: "typed", ShotError: m.shotErr}, nil
}

func TestDesktopActionsKeepTheirResultWhenFollowupCaptureFails(t *testing.T) {
	backend := &mockDesktopBackend{shotErr: errors.New("capture unavailable")}
	g := Gate{
		Backend:           backend,
		Mode:              ModeAsk,
		Policy:            risk.Policy{Enabled: true, AutoUpTo: risk.Medium},
		Target:            &SessionInfo{ID: "1", Desktop: true, Ready: true},
		DesktopDisclosure: NewDesktopDisclosure("test model"),
		Approver:          func(context.Context, Request) (bool, string, error) { return true, "", nil },
	}
	for _, test := range []struct{ tool, args, summary string }{
		{tools.NameDesktopMouse, `{"action":"click","x":10,"y":10}`, "clicked"},
		{tools.NameDesktopKeyboard, `{"action":"type","text":"local fixture"}`, "typed"},
	} {
		result := g.Run(context.Background(), test.tool, []byte(test.args))
		if result.IsError || len(result.Images) != 0 || !strings.Contains(result.Text, `"action":"`+test.summary+`"`) ||
			!strings.Contains(string(result.Structured), `"screenshot_error":"capture unavailable"`) {
			t.Fatalf("%s discarded the executed action: %+v", test.tool, result)
		}
	}
	if backend.clicks != 1 || len(backend.keys) != 1 {
		t.Fatalf("action count: %d clicks, %d keyboard actions", backend.clicks, len(backend.keys))
	}
}

func TestDesktopGateRiskAndApprovalFlow(t *testing.T) {
	png := []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
		0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53,
		0xde, 0x00, 0x00, 0x00, 0x0c, 0x49, 0x44, 0x41,
		0x54, 0x08, 0xd7, 0x63, 0xf8, 0xcf, 0xc0, 0x00,
		0x00, 0x03, 0x01, 0x01, 0x00, 0x18, 0xdd, 0x8d,
		0xb0, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e,
		0x44, 0xae, 0x42, 0x60, 0x82,
	}
	backend := &mockDesktopBackend{shotImg: llm.Image{MediaType: llm.ImagePNG, Data: png}}
	asked := 0
	g := Gate{
		Backend:           backend,
		Policy:            risk.Policy{Enabled: true, AutoUpTo: risk.Medium},
		Mode:              ModeAsk,
		Target:            &SessionInfo{ID: "1", Title: "WinServer", Address: "10.0.0.8:3389", Protocol: "RDP", Desktop: true, Ready: true},
		DesktopDisclosure: NewDesktopDisclosure("test model"),
		Approver: func(_ context.Context, req Request) (bool, string, error) {
			asked++
			if req.Tool == tools.NameDesktopScreenshot && (!strings.Contains(req.Summary, "test model") || !strings.Contains(req.SessionLabel, "WinServer")) {
				t.Fatalf("screenshot approval lacks its recipient or target: %+v", req)
			}
			return req.Assessment.Level <= risk.High, "", nil
		},
	}

	// Capturing the desktop requires explicit consent even in a read-only context.
	res := g.Run(context.Background(), tools.NameDesktopScreenshot, []byte(`{}`))
	if res.IsError || len(res.Images) != 1 || !strings.Contains(res.Text, `"desktop_width":1920`) {
		t.Fatalf("unexpected screenshot result: %+v", res)
	}
	if asked != 1 {
		t.Fatalf("screenshot approval count = %d, want 1", asked)
	}

	// 2. AutoUpTo=Medium 时，普通鼠标点击自动放行并附带跟拍截图。
	res = g.Run(context.Background(), tools.NameDesktopMouse, []byte(`{"action":"click","x":640,"y":360}`))
	if res.IsError || len(res.Images) != 1 || backend.clicks != 1 || asked != 1 {
		t.Fatalf("expected medium mouse click to auto-run, got res=%+v clicks=%d asked=%d", res, backend.clicks, asked)
	}

	// 3. 系统级高危快捷键（Alt+F4）被评定为 High 风险，即使在 Medium 模式下也必须触发人工审批。
	res = g.Run(context.Background(), tools.NameDesktopKeyboard, []byte(`{"action":"key","key":"Alt+F4","screenshot":false}`))
	if res.IsError || asked != 2 {
		t.Fatalf("expected Alt+F4 to trigger High-risk approval, got res=%+v asked=%d", res, asked)
	}

	// 4. Observe 只读模式下拒绝鼠标和键盘控制，仅允许截屏查看。
	g.Mode = ModeObserve
	denied := g.Run(context.Background(), tools.NameDesktopMouse, []byte(`{"action":"click","x":10,"y":10}`))
	if !denied.IsError || !denied.Denied {
		t.Fatalf("expected ModeObserve to deny desktop_mouse, got %+v", denied)
	}
}

func TestDesktopDisclosureIsIndependentOfFullAccessAndScopedToTheSession(t *testing.T) {
	backend := &mockDesktopBackend{}
	asked := 0
	g := Gate{
		Backend:           backend,
		Mode:              ModeAllowAll,
		Target:            &SessionInfo{ID: "1", Title: "First", Desktop: true, Ready: true},
		References:        []SessionInfo{{ID: "2", Title: "Second", Desktop: true, Ready: true}},
		DesktopDisclosure: NewDesktopDisclosure("test model"),
		Approver: func(_ context.Context, request Request) (bool, string, error) {
			asked++
			return request.Session == "2", "", nil
		},
	}
	ctx := context.Background()
	if result := g.Run(ctx, tools.NameDesktopScreenshot, []byte("{}")); !result.Denied || backend.shots != 0 {
		t.Fatalf("denied screenshot reached the backend: %+v", result)
	}
	if result := g.Run(ctx, tools.NameDesktopMouse, []byte(`{"action":"click","x":10,"y":10}`)); !result.Denied || backend.clicks != 0 {
		t.Fatalf("denied follow-up screenshot reached the backend: %+v", result)
	}
	if result := g.Run(ctx, tools.NameDesktopScreenshot, []byte(`{"session":"2"}`)); result.IsError || asked != 2 || backend.shots != 1 {
		t.Fatalf("a second session needs its own approval: %+v, asked=%d", result, asked)
	}
	g.DesktopDisclosure = NewDesktopDisclosure("other model")
	if result := g.Run(ctx, tools.NameDesktopScreenshot, []byte(`{"session":"2"}`)); result.IsError || asked != 3 {
		t.Fatalf("a new request needs a fresh approval: %+v, asked=%d", result, asked)
	}
}

func TestDesktopOCRInputDoesNotReturnImages(t *testing.T) {
	backend := &mockDesktopBackend{shotErr: errors.New("must not capture")}
	g := Gate{
		Backend: backend, DesktopOCR: true,
		Target: &SessionInfo{ID: "1", Desktop: true, Ready: true},
		Policy: risk.Policy{Enabled: true, AutoUpTo: risk.Medium},
		Mode:   ModeAsk,
	}
	if result := g.Run(t.Context(), tools.NameDesktopScreenshot, []byte(`{}`)); !result.Denied {
		t.Fatalf("local OCR mode allowed an unapproved screenshot: %+v", result)
	}
	if result := g.Run(t.Context(), tools.NameDesktopMouse, []byte(`{"action":"click","x":10,"y":10,"screenshot":false}`)); !result.Denied {
		t.Fatalf("local OCR mode allowed a coordinate click: %+v", result)
	}
	keyboard := g.Run(t.Context(), tools.NameDesktopKeyboard, []byte(`{"action":"key","key":"Tab","screenshot":true}`))
	if keyboard.IsError || len(keyboard.Images) != 0 || keyboard.Text != "typed" || len(backend.keys) != 1 {
		t.Fatalf("keyboard tool returned a capture or did not send the key: %+v", keyboard)
	}
	if backend.shots != 0 || backend.clicks != 0 {
		t.Fatalf("legacy desktop actions ran: screenshots=%d clicks=%d", backend.shots, backend.clicks)
	}
	scroll := g.Run(t.Context(), tools.NameDesktopMouse, []byte(`{"action":"scroll","x":120,"y":240,"scroll_y":2,"screenshot":true}`))
	if scroll.IsError || len(scroll.Images) != 0 || !backend.lastMouse.NativePixels || backend.lastMouse.Screenshot {
		t.Fatalf("OCR scroll must use native pixels without sending images: result=%+v args=%+v", scroll, backend.lastMouse)
	}
}

type mockDesktopCropBackend struct {
	mockDesktopBackend
	crops int
}

func (b *mockDesktopCropBackend) DesktopCrop(_ context.Context, _ tools.DesktopInspectArgs) (DesktopCrop, error) {
	b.crops++
	return DesktopCrop{Ref: "sample", Image: llm.Image{MediaType: llm.ImageJPEG, Data: []byte{1}}}, nil
}

func (b *mockDesktopCropBackend) DesktopCropClick(_ context.Context, _ tools.DesktopMouseArgs) (string, error) {
	return "clicked crop", nil
}

func (b *mockDesktopCropBackend) DesktopInspect(_ context.Context, _ tools.DesktopInspectArgs) (string, error) {
	return "[]", nil
}

func (b *mockDesktopCropBackend) DesktopRefLabel(_ context.Context, _ tools.DesktopClickArgs) (string, error) {
	return "label", nil
}

func (b *mockDesktopCropBackend) DesktopClick(_ context.Context, _ tools.DesktopClickArgs) (string, error) {
	return "clicked text", nil
}

func TestDesktopOCRImagesRequireSeparateApproval(t *testing.T) {
	backend := &mockDesktopCropBackend{mockDesktopBackend: mockDesktopBackend{shotImg: llm.Image{MediaType: llm.ImageJPEG, Data: []byte{1}}}}
	allowFull := false
	textPrompts, cropPrompts, fullPrompts := 0, 0, 0
	g := Gate{
		Backend: backend, DesktopOCR: true, Target: &SessionInfo{ID: "1", Desktop: true, Ready: true},
		DesktopDisclosure: NewDesktopDisclosure("sample model"),
		Approver: func(_ context.Context, request Request) (bool, string, error) {
			if request.Session != "1" || !strings.Contains(request.Summary, "sample model for this request") {
				t.Fatalf("wrong session or recipient: %+v", request)
			}
			switch request.Tool {
			case tools.NameDesktopInspect:
				textPrompts++
				return true, "", nil
			case tools.NameDesktopCrop:
				cropPrompts++
				if !strings.Contains(request.Summary, "120 × 80 pixels at ") {
					t.Fatalf("wrong crop approval: %+v", request)
				}
				return true, "", nil
			case tools.NameDesktopScreenshot:
				fullPrompts++
				if !strings.Contains(request.Summary, "full-screen images and recognized screen text") {
					t.Fatalf("wrong full-screen approval: %+v", request)
				}
				return allowFull, "", nil
			default:
				t.Fatalf("unexpected approval: %+v", request)
				return false, "", nil
			}
		},
	}
	readText := func() {
		t.Helper()
		if result := g.Run(t.Context(), tools.NameDesktopInspect, []byte(`{}`)); result.IsError || len(result.Images) != 0 {
			t.Fatalf("OCR must return text: %+v", result)
		}
	}
	readText()
	args := []byte(`{"region":{"x":40,"y":60,"width":120,"height":80}}`)
	if result := g.Run(t.Context(), tools.NameDesktopCrop, args); result.IsError || len(result.Images) != 1 || cropPrompts != 1 {
		t.Fatalf("text approval must not replace the crop prompt: %+v", result)
	}
	if result := g.Run(t.Context(), tools.NameDesktopCrop, args); !result.IsError || len(result.Images) != 0 || !strings.Contains(result.Text, "desktop_inspect") || backend.crops != 1 || cropPrompts != 1 {
		t.Fatalf("second image ran before reading text: %+v", result)
	}
	readText()
	if result := g.Run(t.Context(), tools.NameDesktopCrop, args); result.IsError || len(result.Images) != 1 || cropPrompts != 1 {
		t.Fatalf("same region prompted again: %+v", result)
	}
	readText()
	if result := g.Run(t.Context(), tools.NameDesktopCrop, []byte(`{"region":{"x":41,"y":60,"width":120,"height":80}}`)); result.IsError || len(result.Images) != 1 || cropPrompts != 2 {
		t.Fatalf("a different region needs its own approval: %+v", result)
	}
	readText()
	if denied := g.Run(t.Context(), tools.NameDesktopScreenshot, []byte(`{}`)); !denied.Denied || len(denied.Images) != 0 || backend.shots != 0 {
		t.Fatalf("text or crop approval leaked a full screenshot: %+v", denied)
	}
	allowFull = true
	if denied := g.Run(t.Context(), tools.NameDesktopScreenshot, []byte(`{}`)); !denied.Denied || fullPrompts != 1 {
		t.Fatalf("a declined full-screen approval was requested again: %+v", denied)
	}
	g.DesktopDisclosure = NewDesktopDisclosure("sample model")
	for i := range 2 {
		if result := g.Run(t.Context(), tools.NameDesktopScreenshot, []byte(`{}`)); result.IsError || len(result.Images) != 1 {
			t.Fatalf("approved screenshot was not returned: %+v", result)
		}
		if i == 0 {
			blocked := g.Run(t.Context(), tools.NameDesktopScreenshot, []byte(`{}`))
			if !blocked.IsError || len(blocked.Images) != 0 || !strings.Contains(blocked.Text, "desktop_inspect") || fullPrompts != 2 {
				t.Fatalf("repeated screenshot bypassed OCR or prompted again: %+v", blocked)
			}
		}
		readText()
	}
	if textPrompts != 1 || cropPrompts != 2 || backend.crops != 3 || fullPrompts != 2 || backend.shots != 2 {
		t.Fatalf("approval scope mismatch: text prompts=%d, crop prompts=%d crops=%d, full prompts=%d shots=%d", textPrompts, cropPrompts, backend.crops, fullPrompts, backend.shots)
	}
	if backend.lastShot.MaxEdge != tools.MaxScreenshotEdge || !backend.lastShot.WithClickRef {
		t.Fatalf("wrong full screenshot defaults: %+v", backend.lastShot)
	}
}
