//go:build darwin || windows || linux

package workbench

import (
	"bytes"
	"image"
	"image/png"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"pshell/internal/ai/agent"
	"pshell/internal/ai/gate"
	"pshell/internal/ai/llm"
	"pshell/internal/ai/tools"
)

func TestDesktopCardsHideCoordinatesAndPreviewTheActualResult(t *testing.T) {
	state := agentPanel(t)
	invalidator := new(app.Invalidator)
	state.options.Invalidate = invalidator.Invalidate
	canvas := new(gfx.Canvas)
	run := &aiRun{open: -1}
	state.ai.run = run
	call := llm.ToolCall{ID: "click", Name: tools.NameDesktopMouse, Arguments: `{"action":"click","x":390,"y":20}`}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 96, 54))); err != nil {
		t.Fatal(err)
	}
	state.aiEvent(run, agent.Event{Kind: agent.EventToolStart, Call: call})
	state.aiEvent(run, agent.Event{Kind: agent.EventToolDone, Call: call, Result: gate.Result{
		Text:   `{"action":"click at desktop (738, 38)"}`,
		Images: []llm.Image{{MediaType: llm.ImagePNG, Data: encoded.Bytes()}},
	}})
	state.ai.run = nil
	state.ai.items = append(state.ai.items, aiItem{kind: aiTool, call: llm.ToolCall{
		ID: "press", Name: tools.NameDesktopKeyboard, Arguments: `{"action":"key","key":"enter"}`,
	}, status: aiToolDone, result: `{"screenshot_error":"frame unavailable"}`})
	view, err := headless.Open(state.WindowConfig(app.Config{
		Width: 1200, Height: 800, Tree: Tree(), Invalidator: invalidator,
		Paint: state.Paint, OnResize: state.Resize, OnPointer: state.Pointer,
		OnKey: state.Key, OnWake: state.Wake,
	}), canvas, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(view.Close)
	m := state.messages.AIPanel
	if !view.HasText(m.DesktopClick) || !view.HasText(m.DesktopPreviewFailed) {
		t.Fatal("desktop action or screenshot failure was not summarized")
	}
	if view.HasText("(390, 20)") || view.HasText("(738, 38)") || view.HasText(m.ShowOutput) {
		t.Fatal("desktop coordinates or raw output were shown by default")
	}
	if _, ok := hitByIDSnapshot(view.Snapshot().Hits, hitAIScreenshots.At(1)); ok {
		t.Fatal("a tool without an image offered a screenshot")
	}
	click := func(id gfx.ID) {
		t.Helper()
		x, y := tabHitCenter(t, view, id)
		if err := view.Click(x, y); err != nil {
			t.Fatal(err)
		}
	}
	click(hitAIScreenshots.At(0))
	pumpUntil(t, state, "the screenshot to decode", func() bool {
		shot := state.ai.panel.desktopPreview
		return shot != nil && shot.bitmap.Width == 96
	})
	if err := view.Driver().Paint(); err != nil {
		t.Fatal(err)
	}
	drawsScreenshot := func() bool {
		for _, drawn := range canvas.Images() {
			if drawn.Bitmap.Width == 96 && drawn.Bitmap.Height == 54 {
				return true
			}
		}
		return false
	}
	if !drawsScreenshot() || !view.HasText(m.DesktopHideScreenshot) {
		t.Fatalf("clicking the screenshot did not render the captured image: drawn=%v label=%v size=%+v", drawsScreenshot(), view.HasText(m.DesktopHideScreenshot), state.ai.panel.rows[0].previewSize)
	}
	click(hitAIScreenshots.At(0))
	if drawsScreenshot() {
		t.Fatal("closing the preview left the image on the canvas")
	}
	click(hitAIRows.At(0))
	if !view.HasText("(390, 20)") || !view.HasText("(738, 38)") {
		t.Fatal("operation details did not reveal coordinates and output")
	}
}
