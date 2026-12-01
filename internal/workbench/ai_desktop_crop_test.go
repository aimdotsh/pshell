// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"bytes"
	"encoding/json"
	"image/jpeg"
	"path/filepath"
	"strings"
	"testing"

	"pshell/internal/ai/agent"
	"pshell/internal/ai/llm"
	"pshell/internal/ai/risk"
	"pshell/internal/ai/store"
	"pshell/internal/ai/tools"
	"pshell/internal/desktop"
	"pshell/internal/desktop/ocr"
	"pshell/internal/sshconn"
)

type cropTestDesktop struct {
	*capturableDesktop
	changed bool
	wheel   desktop.Wheel
	wheelX  int
	wheelY  int
}

func (d *cropTestDesktop) CaptureScreen() (int, int, []byte, error) {
	w, h, pixels, err := d.capturableDesktop.CaptureScreen()
	d.recMu.Lock()
	defer d.recMu.Unlock()
	if d.changed {
		pixels[(100*w+140)*4] = 255
	}
	return w, h, pixels, err
}

func (d *cropTestDesktop) SendWheel(x, y int, wheel desktop.Wheel, _ desktop.Buttons) error {
	d.recMu.Lock()
	defer d.recMu.Unlock()
	d.wheel, d.wheelX, d.wheelY = wheel, x, y
	return nil
}

func TestAIDesktopOCRScrollAndApprovedCrop(t *testing.T) {
	if !ocr.Available {
		t.Skip("requires macOS OCR")
	}
	for _, mode := range []string{"unchanged", "changed", "keyboard invalidated"} {
		t.Run(mode, func(t *testing.T) {
			remote := &cropTestDesktop{capturableDesktop: newCapturableDesktop(640, 360)}
			var cropClick, answer, retryAnswer string
			var imageOK, scrollOK bool
			turnAfterCrop := 2
			if mode == "keyboard invalidated" {
				turnAfterCrop++
			}
			model := &scriptedModel{turn: func(index int, request llm.Request) []llm.Event {
				result := request.Messages[len(request.Messages)-1]
				switch index {
				case 0:
					return toolTurn(tools.NameDesktopMouse, `{"action":"scroll","x":115,"y":220,"scroll_y":2}`)
				case 1:
					scrollOK = len(result.Images) == 0 && strings.Contains(result.Text, "scrolled")
					return toolTurn(tools.NameDesktopCrop, `{"region":{"x":130,"y":90,"width":110,"height":80}}`)
				case 2:
					if len(result.Images) == 1 {
						info, err := jpeg.DecodeConfig(bytes.NewReader(result.Images[0].Data))
						imageOK = err == nil && info.Width == 110 && info.Height == 80
					}
					var crop struct {
						Ref string `json:"crop_ref"`
					}
					_ = json.Unmarshal([]byte(result.Text), &crop)
					args, _ := json.Marshal(map[string]any{"action": "click", "crop_ref": crop.Ref, "x": 30, "y": 25})
					cropClick = string(args)
					if mode == "changed" {
						remote.recMu.Lock()
						remote.changed = true
						remote.recMu.Unlock()
					}
					if mode == "keyboard invalidated" {
						return toolTurn(tools.NameDesktopKeyboard, `{"action":"key","key":"Escape"}`)
					}
					return toolTurn(tools.NameDesktopMouse, cropClick)
				case turnAfterCrop:
					return toolTurn(tools.NameDesktopMouse, cropClick)
				case turnAfterCrop + 1:
					answer = result.Text
					return toolTurn(tools.NameDesktopMouse, cropClick)
				default:
					retryAnswer = result.Text
					return textTurn("Done")
				}
			}}
			_, options := newWorld(t)
			options.Invalidate = func() {}
			options.AIStorePath = filepath.Join(t.TempDir(), "ai.db")
			options.AIProvider = func(store.Provider) llm.Provider { return model }
			state := newTestState(t, options)
			t.Cleanup(state.Close)
			withModel(t, state)
			state.aiSetAutoUpTo(risk.Medium)
			state.sessions = append(state.sessions, Session{
				ID: 77, Title: "Isolated crop test", phase: sshconn.PhaseConnected,
				host: Host{Protocol: protocolRDP}, term: newTerminal(80, 24), desk: newDesktopView(remote, true),
			})
			state.activeSessionID, state.activeSection = 77, sectionTerminal
			ask(state, "Scroll and identify an icon", agent.ModeAgent)
			pumpUntil(t, state, "crop disclosure", func() bool { return len(state.ai.approvals) == 1 })
			if req := state.ai.approvals[0].request; req.Tool != tools.NameDesktopCrop || req.Session != "77" {
				t.Fatalf("wrong crop disclosure: %+v", req)
			}
			state.aiAnswerApproval(true)
			pumpUntil(t, state, "crop request finish", func() bool { return state.ai.run == nil })
			for _, message := range state.ai.history {
				if message.Role == llm.RoleTool && len(message.Images) != 0 {
					t.Fatal("crop image survived the approved request")
				}
			}
			if !scrollOK || !imageOK || !strings.Contains(retryAnswer, "stale") {
				t.Fatalf("invalid OCR fallback: scroll=%v crop=%v second click=%q", scrollOK, imageOK, retryAnswer)
			}
			if remote.wheel.Y != 2 || remote.wheelX != 115 || remote.wheelY != 220 {
				t.Fatalf("wrong scroll location: at (%d, %d) wheel=%+v", remote.wheelX, remote.wheelY, remote.wheel)
			}
			remote.mu.Lock()
			points := append([][2]int(nil), remote.pointer...)
			remote.mu.Unlock()
			if mode == "unchanged" {
				if len(points) != 3 || points[1] != [2]int{160, 115} || !strings.Contains(answer, `"dispatched":true`) {
					t.Fatalf("wrong click translation: points=%v answer=%s", points, answer)
				}
			} else if len(points) != 0 || !strings.Contains(answer, "stale") {
				t.Fatalf("stale crop was clicked: points=%v answer=%s", points, answer)
			}
		})
	}
}
