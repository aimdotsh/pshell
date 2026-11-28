// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package gate

import (
	"context"
	"strings"
	"testing"

	"pshell/internal/ai/llm"
	"pshell/internal/ai/risk"
	"pshell/internal/ai/tools"
)

type mockDesktopBackend struct {
	fakeBackend
	shots   int
	clicks  int
	keys    []string
	shotImg llm.Image
}

func (m *mockDesktopBackend) DesktopScreenshot(_ context.Context, _ tools.DesktopScreenshotArgs) (DesktopShot, error) {
	m.shots++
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
	return DesktopActionResult{Summary: "typed"}, nil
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
		Backend: backend,
		Policy:  risk.Policy{Enabled: true, AutoUpTo: risk.Medium},
		Mode:    ModeAsk,
		Target:  &SessionInfo{ID: "1", Title: "WinServer", Address: "10.0.0.8:3389", Protocol: "RDP", Desktop: true, Ready: true},
		Approver: func(_ context.Context, req Request) (bool, string, error) {
			asked++
			return req.Assessment.Level <= risk.High, "", nil
		},
	}

	// 1. 截屏属于只读低风险操作，无需询问即可返回图像与坐标空间说明。
	res := g.Run(context.Background(), tools.NameDesktopScreenshot, []byte(`{}`))
	if res.IsError || len(res.Images) != 1 || !strings.Contains(res.Text, `"desktop_width":1920`) {
		t.Fatalf("unexpected screenshot result: %+v", res)
	}
	if asked != 0 {
		t.Fatalf("screenshot should not ask for approval, asked=%d", asked)
	}

	// 2. AutoUpTo=Medium 时，普通鼠标点击自动放行并附带跟拍截图。
	res = g.Run(context.Background(), tools.NameDesktopMouse, []byte(`{"action":"click","x":640,"y":360}`))
	if res.IsError || len(res.Images) != 1 || backend.clicks != 1 || asked != 0 {
		t.Fatalf("expected medium mouse click to auto-run, got res=%+v clicks=%d asked=%d", res, backend.clicks, asked)
	}

	// 3. 系统级高危快捷键（Alt+F4）被评定为 High 风险，即使在 Medium 模式下也必须触发人工审批。
	res = g.Run(context.Background(), tools.NameDesktopKeyboard, []byte(`{"action":"key","key":"Alt+F4","screenshot":false}`))
	if res.IsError || asked != 1 {
		t.Fatalf("expected Alt+F4 to trigger High-risk approval, got res=%+v asked=%d", res, asked)
	}

	// 4. Observe 只读模式下拒绝鼠标和键盘控制，仅允许截屏查看。
	g.Mode = ModeObserve
	denied := g.Run(context.Background(), tools.NameDesktopMouse, []byte(`{"action":"click","x":10,"y":10}`))
	if !denied.IsError || !denied.Denied {
		t.Fatalf("expected ModeObserve to deny desktop_mouse, got %+v", denied)
	}
}
