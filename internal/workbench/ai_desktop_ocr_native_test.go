//go:build (darwin && cgo) || windows

package workbench

import (
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"pshell/internal/ai/agent"
	"pshell/internal/ai/llm"
	"pshell/internal/ai/risk"
	"pshell/internal/ai/store"
	"pshell/internal/ai/tools"
	"pshell/internal/desktop"
	"pshell/internal/desktop/ocr"
	"pshell/internal/sshconn"
)

type ocrTestDesktop struct {
	*capturableDesktop
	frames [3][]byte
	frame  int
	hits   int
}

func (d *ocrTestDesktop) CaptureScreen() (int, int, []byte, error) {
	d.recMu.Lock()
	defer d.recMu.Unlock()
	w, h := d.Size()
	return w, h, d.frames[d.frame], nil
}

func (d *ocrTestDesktop) SendPointer(x, y int, buttons desktop.Buttons) error {
	d.recMu.Lock()
	defer d.recMu.Unlock()
	if buttons&desktop.ButtonLeft != 0 {
		d.hits++
		d.frame = 2
	}
	return d.capturableDesktop.SendPointer(x, y, buttons)
}

func ocrTestFrame(t *testing.T, face font.Face, x int, word string) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 640, 360))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	ink := font.Drawer{Dst: img, Src: image.NewUniform(color.Black), Face: face, Dot: fixed.P(x, 160)}
	ink.DrawString(word)
	return img.Pix // Black and white have the same channels in BGRA and RGBA.
}

func TestAIDesktopOCRInspectsClicksAndVerifiesWithoutImages(t *testing.T) {
	fontData, err := opentype.Parse(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	face, err := opentype.NewFace(fontData, &opentype.FaceOptions{Size: 34, DPI: 72})
	if err != nil {
		t.Fatal(err)
	}
	defer face.Close()
	// Vision loads its on-device recognizer on the first call. Keep that outside
	// the workbench's usual timeout for an already running assistant request.
	initial := ocrTestFrame(t, face, 70, "Connect")
	if _, err := ocr.Recognize(t.Context(), 640, 360, initial); err != nil {
		t.Fatal(err)
	}

	confirmed := ocrTestFrame(t, face, 70, "Connected")
	proof, err := ocr.Recognize(t.Context(), 640, 360, confirmed)
	if err != nil || !desktopExpectedText(proof, "Connected") {
		t.Fatalf("native OCR could not read the verification fixture: %+v %v", proof, err)
	}
	for _, moved := range []bool{false, true} {
		name := "verified click"
		if moved {
			name = "moved target"
		}
		t.Run(name, func(t *testing.T) {
			remote := &ocrTestDesktop{
				capturableDesktop: newCapturableDesktop(640, 360),
				frames: [3][]byte{initial,
					ocrTestFrame(t, face, 320, "Connect"), confirmed},
			}
			var response, staleResponse, clickArgs string
			var offered, deniedImages bool
			model := &scriptedModel{turn: func(index int, request llm.Request) []llm.Event {
				for _, message := range request.Messages {
					if message.Role == llm.RoleTool && len(message.Images) != 0 {
						deniedImages = true
					}
				}
				result := ""
				if len(request.Messages) > 0 {
					result = request.Messages[len(request.Messages)-1].Text
				}
				switch index {
				case 0:
					var inspect, click, scroll, fullScreenshot bool
					for _, spec := range request.Tools {
						switch spec.Name {
						case tools.NameDesktopInspect:
							inspect = true
						case tools.NameDesktopClick:
							click = true
						case tools.NameDesktopScreenshot:
							fullScreenshot = true
						case tools.NameDesktopMouse:
							scroll = true
						}
					}
					offered = inspect && click && scroll && fullScreenshot && strings.Contains(request.System, "start with desktop_inspect")
					return toolTurn(tools.NameDesktopInspect, `{"region":{"x":40,"y":100,"width":230,"height":110}}`)
				case 1:
					var labels []desktopOCRLabel
					_ = json.Unmarshal([]byte(result), &labels)
					for _, label := range labels {
						if label.Text == "Connect" && label.Box[0] >= 60 && label.Box[1] >= 100 {
							raw, _ := json.Marshal(map[string]string{"ref": label.Ref, "expect_text": "Connected"})
							clickArgs = string(raw)
						}
					}
					if clickArgs == "" {
						response = result
						return textTurn("Could not read the target")
					}
					if moved {
						remote.recMu.Lock()
						remote.frame = 1
						remote.recMu.Unlock()
					}
					return toolTurn(tools.NameDesktopClick, clickArgs)
				case 2:
					response = result
					return toolTurn(tools.NameDesktopClick, clickArgs)
				default:
					staleResponse = result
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
			if !state.ai.settings.desktopOCR {
				t.Fatal("local OCR should be enabled by default")
			}
			state.aiSetAutoUpTo(risk.Medium)
			view := newDesktopView(remote, true)
			state.sessions = append(state.sessions, Session{
				ID: 77, Title: "Test desktop", phase: sshconn.PhaseConnected,
				host: Host{Protocol: protocolRDP}, term: newTerminal(80, 24), desk: view,
			})
			state.activeSessionID, state.activeSection = 77, sectionTerminal
			ask(state, "Inspect and click Connect", agent.ModeAgent)
			pumpUntil(t, state, "OCR text disclosure", func() bool { return len(state.ai.approvals) == 1 })
			if request := state.ai.approvals[0].request; request.Tool != tools.NameDesktopInspect || request.Session != "77" {
				t.Fatalf("wrong OCR text approval: %+v", request)
			}
			state.aiAnswerApproval(true)
			pumpUntil(t, state, "OCR request finish", func() bool { return state.ai.run == nil })
			if !offered || deniedImages || clickArgs == "" {
				t.Fatalf("incorrect OCR tools or response: offered=%v images=%v response=%s", offered, deniedImages, response)
			}
			if !strings.Contains(staleResponse, "stale") {
				t.Fatalf("used ref was accepted again: %s", staleResponse)
			}
			remote.recMu.Lock()
			hits := remote.hits
			remote.recMu.Unlock()
			if moved {
				if hits != 0 || !strings.Contains(response, "stale") {
					t.Fatalf("moved label clicked: hits=%d response=%s", hits, response)
				}
			} else if hits != 1 || !strings.Contains(response, `"verification":"confirmed"`) {
				t.Fatalf("click or readback failed: hits=%d response=%s", hits, response)
			}
		})
	}
}
