// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	NameDesktopInspect   = "desktop_inspect"
	NameDesktopClick     = "desktop_click"
	NameDesktopCrop      = "desktop_crop"
	MaxDesktopCropWidth  = 640
	MaxDesktopCropHeight = 480
)

type DesktopRegion struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

type DesktopInspectArgs struct {
	Session string
	Region  *DesktopRegion
	WaitMS  int
}

type DesktopClickArgs struct {
	Session    string
	Ref        string
	ExpectText string
}

var desktopRegionSchema = fmt.Sprintf(`{"type":"object","properties":{
	"x":{"type":"integer","minimum":0,"maximum":%d},
	"y":{"type":"integer","minimum":0,"maximum":%d},
	"width":{"type":"integer","minimum":1,"maximum":%d},
	"height":{"type":"integer","minimum":1,"maximum":%d}
},"required":["x","y","width","height"],"additionalProperties":false}`, MaxDesktopCoordinate, MaxDesktopCoordinate, MaxDesktopCropWidth, MaxDesktopCropHeight)

var desktopOCRSpecs = []Spec{
	{
		Name: NameDesktopInspect, Kind: Read,
		Description: "Read visible text from the selected RDP or VNC desktop via local OCR. Returns text, fresh refs, and boxes [x,y,width,height] in native desktop pixels. Omit region for a broad scan or use one around a menu or dialog to find small labels. Call again after every click, key, or scroll that can change the layout.",
		Schema: json.RawMessage(`{"type":"object","properties":{
			"session":{"type":"string","maxLength":256,"description":"Session id from list_sessions. Uses the locked primary session when omitted."},
			"wait_ms":{"type":"integer","minimum":0,"maximum":1500,"description":"Optional wait for a recently opened menu or dialog to render."},
			"region":` + desktopRegionSchema + `
		},"additionalProperties":false}`),
	},
	{
		Name: NameDesktopClick, Kind: Exec,
		Description: "Click a text ref from the latest desktop_inspect after matching it against the live desktop. Optionally wait for an exact newly visible line of text to verify the outcome. Use a new inspection after each click. Never repeat a click when dispatch or verification is uncertain.",
		Schema: json.RawMessage(`{"type":"object","properties":{
			"session":{"type":"string","maxLength":256,"description":"Same session as the inspection. Uses the locked primary session when omitted."},
			"ref":{"type":"string","minLength":1,"maxLength":64,"description":"Exact ref from desktop_inspect."},
			"expect_text":{"type":"string","minLength":1,"maxLength":256,"description":"Exact new line that confirms the action, such as a dialog title."}
		},"required":["ref"],"additionalProperties":false}`),
	},
	{
		Name: NameDesktopCrop, Kind: Read,
		Description: "Request approval to share a small desktop image for a specific icon or control that local OCR could not identify. Use the smallest region around nearby OCR boxes in native desktop pixels. Never call routinely after actions. If approved, use crop_ref and the image's local x/y with desktop_mouse for one click.",
		Schema: json.RawMessage(`{"type":"object","properties":{
			"session":{"type":"string","maxLength":256,"description":"Uses the locked primary session when omitted."},
			"region":` + desktopRegionSchema + `
		},"required":["region"],"additionalProperties":false}`),
	},
}

var desktopOCRMouseSpec = Spec{
	Name: NameDesktopMouse, Kind: Exec,
	Description: "Scroll without an image or click a specific control in the latest approved desktop_crop or desktop_screenshot. Scroll at x/y in native desktop pixels from a fresh OCR box or omit them to scroll at the pointer. For click, pass the exact crop_ref and x/y measured from the top left of the returned image. Never guess a click position, retry a stale click, or press Enter on an unknown focus. This tool returns only text. Inspect again after an action.",
	Schema: json.RawMessage(`{"type":"object","properties":{
		"session":{"type":"string","maxLength":256},
		"action":{"type":"string","enum":["scroll","click"]},
		"x":{"type":"integer","minimum":0,"maximum":16384},
		"y":{"type":"integer","minimum":0,"maximum":16384},
		"scroll_x":{"type":"integer","minimum":-20,"maximum":20},
		"scroll_y":{"type":"integer","minimum":-20,"maximum":20},
		"crop_ref":{"type":"string","minLength":1,"maxLength":64}
	},"required":["action"],"additionalProperties":false}`),
}

var desktopOCRScreenshotSpec = Spec{
	Name: NameDesktopScreenshot, Kind: Read,
	Description: "Request separate approval to share the entire RDP or VNC desktop as one image. Use when the user asks for a complete screenshot or the layout across the screen is needed. Do not assemble a full screen from multiple crops. Always preserve the whole frame, scaling its longer edge only if needed. To click, use crop_ref and x/y in the returned image. Continue to prefer desktop_inspect for text.",
	Schema: json.RawMessage(fmt.Sprintf(`{"type":"object","properties":{
		"session":{"type":"string","maxLength":256,"description":"Uses the locked primary session when omitted."},
		"wait_ms":{"type":"integer","minimum":0,"maximum":%d},
		"max_edge":{"type":"integer","minimum":%d,"maximum":%d,"default":%d,"description":"Limit the longest image edge while retaining the entire screen."}
	},"additionalProperties":false}`, MaxDesktopWaitMS, MinScreenshotEdge, MaxScreenshotEdge, MaxScreenshotEdge)),
}

// DesktopOCRInApp exposes OCR, text-only input, and explicitly approved images.
func DesktopOCRInApp() []Spec {
	var catalog []Spec
	for _, spec := range InApp() {
		switch spec.Name {
		case NameDesktopScreenshot:
			spec = desktopOCRScreenshotSpec
		case NameDesktopMouse:
			spec = desktopOCRMouseSpec
		case NameDesktopKeyboard:
			spec.Description = "Send text or a shortcut to the focused remote desktop. Focus a field by its text ref when possible, then use desktop_inspect to check the result. This mode only returns text."
			var schema map[string]json.RawMessage
			var properties map[string]json.RawMessage
			_ = json.Unmarshal(spec.Schema, &schema)
			_ = json.Unmarshal(schema["properties"], &properties)
			delete(properties, "screenshot")
			delete(properties, "settle_ms")
			schema["properties"], _ = json.Marshal(properties)
			spec.Schema, _ = json.Marshal(schema)
		}
		catalog = append(catalog, spec)
	}
	return append(catalog, desktopOCRSpecs...)
}

func DecodeDesktopInspect(raw []byte) (DesktopInspectArgs, error) {
	var w struct {
		Session *string        `json:"session"`
		Region  *DesktopRegion `json:"region"`
		WaitMS  int            `json:"wait_ms"`
	}
	if err := decode(raw, &w); err != nil {
		return DesktopInspectArgs{}, err
	}
	id, err := session(w.Session)
	if err == nil && (w.WaitMS < 0 || w.WaitMS > 1500) {
		err = errors.New("wait_ms must be between 0 and 1500")
	}
	if err == nil && w.Region != nil {
		r := w.Region
		if r.X < 0 || r.Y < 0 || r.X > MaxDesktopCoordinate || r.Y > MaxDesktopCoordinate ||
			r.Width < 1 || r.Height < 1 || r.Width > MaxDesktopCropWidth || r.Height > MaxDesktopCropHeight {
			err = fmt.Errorf("region must have a valid desktop origin and dimensions up to %d by %d pixels", MaxDesktopCropWidth, MaxDesktopCropHeight)
		}
	}
	return DesktopInspectArgs{Session: id, Region: w.Region, WaitMS: w.WaitMS}, err
}

func DecodeDesktopClick(raw []byte) (DesktopClickArgs, error) {
	var w struct {
		Session    *string `json:"session"`
		Ref        string  `json:"ref"`
		ExpectText string  `json:"expect_text"`
	}
	if err := decode(raw, &w); err != nil {
		return DesktopClickArgs{}, err
	}
	id, err := session(w.Session)
	if err != nil {
		return DesktopClickArgs{}, err
	}
	if !validDesktopRef(w.Ref) {
		return DesktopClickArgs{}, errors.New("ref must be the exact identifier from desktop_inspect")
	}
	if utf8.RuneCountInString(w.ExpectText) > 256 {
		return DesktopClickArgs{}, errors.New("expect_text must have at most 256 characters")
	}
	return DesktopClickArgs{Session: id, Ref: w.Ref, ExpectText: strings.TrimSpace(w.ExpectText)}, nil
}

func validDesktopRef(ref string) bool {
	return len(ref) > 0 && len(ref) <= 64 && !strings.ContainsAny(ref, " \r\n\t")
}
