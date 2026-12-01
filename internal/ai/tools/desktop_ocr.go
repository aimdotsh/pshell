// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"
)

const (
	NameDesktopInspect = "desktop_inspect"
	NameDesktopClick   = "desktop_click"
)

type DesktopInspectArgs struct {
	Session string
}

type DesktopClickArgs struct {
	Session    string
	Ref        string
	ExpectText string
}

var desktopOCRSpecs = []Spec{
	{
		Name: NameDesktopInspect, Kind: Read,
		Description: "Read visible text from the selected RDP or VNC desktop using local OCR. Returns text labels and per-inspection refs. Always inspect first and refresh after a layout change.",
		Schema: json.RawMessage(`{"type":"object","properties":{
			"session":{"type":"string","maxLength":256,"description":"Session id from list_sessions. Uses the locked primary session when omitted."}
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
}

// DesktopOCRInApp replaces the image and coordinate tools in this request.
func DesktopOCRInApp() []Spec {
	var catalog []Spec
	for _, spec := range InApp() {
		switch spec.Name {
		case NameDesktopScreenshot, NameDesktopMouse:
			continue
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
		Session *string `json:"session"`
	}
	if err := decode(raw, &w); err != nil {
		return DesktopInspectArgs{}, err
	}
	id, err := session(w.Session)
	return DesktopInspectArgs{Session: id}, err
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
	if len(w.Ref) == 0 || len(w.Ref) > 64 || strings.ContainsAny(w.Ref, " \r\n\t") {
		return DesktopClickArgs{}, errors.New("ref must be the exact identifier from desktop_inspect")
	}
	if utf8.RuneCountInString(w.ExpectText) > 256 {
		return DesktopClickArgs{}, errors.New("expect_text must have at most 256 characters")
	}
	return DesktopClickArgs{Session: id, Ref: w.Ref, ExpectText: strings.TrimSpace(w.ExpectText)}, nil
}
