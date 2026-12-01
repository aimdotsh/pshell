// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"pshell/internal/ai/llm"
	"pshell/internal/ai/tools"
	"pshell/internal/filecontent"
	"pshell/internal/i18n"
)

const (
	aiDesktopPreviewBudget = 32 << 20
	aiDesktopPreviewCount  = 64
	aiDesktopImageLimit    = 8 << 20
)

type aiDesktopPreview struct {
	source *byte
	bitmap gfx.Bitmap
}

func aiDesktopTool(name string) bool {
	return name == tools.NameDesktopScreenshot || name == tools.NameDesktopMouse || name == tools.NameDesktopKeyboard ||
		name == tools.NameDesktopInspect || name == tools.NameDesktopClick || name == tools.NameDesktopCrop
}

func aiDesktopActionTitle(m i18n.AIPanelMessages, call llm.ToolCall) string {
	switch call.Name {
	case tools.NameDesktopMouse:
		if args, err := tools.DecodeDesktopOCRMouse([]byte(call.Arguments)); err == nil {
			switch args.Action {
			case tools.MouseClick:
				return m.DesktopClick
			case tools.MouseDoubleClick:
				return m.DesktopDoubleClick
			case tools.MouseRightClick:
				return m.DesktopRightClick
			case tools.MouseMiddleClick:
				return m.DesktopMiddleClick
			case tools.MouseMove:
				return m.DesktopMove
			case tools.MouseDown:
				return m.DesktopMouseDown
			case tools.MouseUp:
				return m.DesktopMouseUp
			case tools.MouseDrag:
				return m.DesktopDrag
			case tools.MouseScroll:
				return m.DesktopScroll
			}
		}
	case tools.NameDesktopKeyboard:
		if args, err := tools.DecodeDesktopKeyboard([]byte(call.Arguments)); err == nil {
			switch args.Action {
			case tools.KeyboardType:
				return m.DesktopType
			case tools.KeyboardPaste:
				return m.DesktopPaste
			case tools.KeyboardKey:
				return fmt.Sprintf(m.DesktopKeyFmt, args.Key)
			}
		}
	}
	return aiToolTitle(m, call.Name)
}

func aiDesktopScreenshotFailed(result string) bool {
	var info struct {
		Error string `json:"screenshot_error"`
	}
	return json.Unmarshal([]byte(result), &info) == nil && info.Error != ""
}

// keepAIDesktopScreenshot keeps recent encoded previews in this conversation's
// memory. The model's history and on-disk conversation never reference them.
func (state *State) keepAIDesktopScreenshot(item *aiItem, images []llm.Image) {
	if len(images) == 0 || len(images[0].Data) == 0 || len(images[0].Data) > aiDesktopImageLimit {
		return
	}
	item.screenshot = images[0].Data
	ai := &state.ai
	remaining, count := aiDesktopPreviewBudget, aiDesktopPreviewCount
	for index := len(ai.items) - 1; index >= 0; index-- {
		shot := ai.items[index].screenshot
		if len(shot) == 0 {
			continue
		}
		remaining, count = remaining-len(shot), count-1
		if remaining < 0 || count < 0 {
			if preview := ai.panel.desktopPreview; preview != nil && preview.source == &shot[0] {
				ai.panel.desktopPreview = nil
			}
			ai.items[index].screenshot = nil
		}
	}
}

func (state *State) aiScreenshotPreview(item *aiItem) *aiDesktopPreview {
	preview := state.ai.panel.desktopPreview
	if preview == nil || len(item.screenshot) == 0 || preview.source != &item.screenshot[0] {
		return nil
	}
	return preview
}

func (state *State) aiToggleScreenshot(index int) {
	ai := &state.ai
	if index < 0 || index >= len(ai.items) || len(ai.items[index].screenshot) == 0 {
		return
	}
	item := &ai.items[index]
	if state.aiScreenshotPreview(item) != nil {
		ai.panel.desktopPreview = nil
		return
	}
	data := item.screenshot
	preview := &aiDesktopPreview{source: &data[0]}
	ai.panel.desktopPreview = preview
	go func() {
		image, err := filecontent.DecodeImage(data, "desktop.jpg")
		digest := sha256.Sum256(data)
		state.aiPost(func(s *State) {
			if s.ai.panel.desktopPreview != preview {
				return
			}
			if err != nil || image == nil {
				s.ai.panel.desktopPreview = nil
				s.ai.notice = s.messages.AIPanel.DesktopPreviewFailed
				return
			}
			preview.bitmap = gfx.Bitmap{
				Pix: image.Pix, Width: image.Width, Height: image.Height, Stride: image.Width * 4,
				ID: binary.LittleEndian.Uint64(digest[:8]), Version: 1,
			}
		})
	}()
}

func (state *State) declareAIDesktopScreenshot(f aiRowFrame, index int, view *aiRowView, item *aiItem) {
	m, pal := state.messages.AIPanel, state.pal
	preview := state.aiScreenshotPreview(item)
	label, icon := m.DesktopShowScreenshot, iconChevronRight
	if preview != nil {
		label, icon = m.DesktopHideScreenshot, iconChevronDown
	}
	f.Row().Height(aiToolHeader).Gap(6).Items(ui.Center).Radius(radius.item).
		Hover(ui.Look{}.Background(pal.surfaceSoft)).HitWith(hitAIScreenshots.At(index), label, gfx.HitOptions{Role: gfx.RoleButton, Expanded: preview != nil}).Children(func() {
		f.Icon(lucideIcons[icon]).Size(12, 12).Color(pal.muted)
		f.Icon(lucideIcons[iconImage]).Size(13, 13).Color(pal.accent)
		f.Text(label).FontSize(metrics.FontSizeS).Weight(gfx.WeightMedium).Color(pal.accent).LineHeight(16)
	})
	if preview != nil && view.previewSize.Width > 0 {
		ui.Image(f.c, preview.bitmap).Size(view.previewSize.Width, view.previewSize.Height).Self(ui.Center).MarginSides(0, 0, aiToolAfterOut, 0)
	}
}
