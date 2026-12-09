package workbench

import (
	"strconv"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/text"
)

func (state *State) smartHostPasteEnabled() bool {
	return state.modal == modalNewHost && state.hostDialogMode == hostDialogAdd &&
		state.editor.protocol != protocolSerial && state.editor.protocol != protocolWSL
}

func (state *State) smartHostAddressInput(native *app.TextInput) *app.TextInput {
	input := &state.hostAddressInput
	onEvent := input.OnEvent
	if onEvent == nil {
		onEvent = state.hostAddressTextEvent
	}
	*input = *native
	input.Editor = nil // Viva calls OnEvent for application-owned text input.
	input.OnEvent = onEvent
	input.State = app.TextStateOf(&state.editor.address)
	return input
}

func (state *State) smartHostLabelInput(native *app.TextInput) *app.TextInput {
	input := &state.hostLabelInput
	onEvent := input.OnEvent
	if onEvent == nil {
		onEvent = state.hostLabelTextEvent
	}
	*input = *native
	input.Editor = nil // Viva calls OnEvent for application-owned text input.
	input.OnEvent = onEvent
	input.State = app.TextStateOf(&state.editor.label)
	return input
}

// Both the keyboard and native edit menu deliver TextPaste to the address field.
func (state *State) hostAddressTextEvent(event app.TextEvent) (app.TextState, error) {
	address := &state.editor.address
	if event.Kind == app.TextPaste && state.smartHostPasteEnabled() {
		if endpoint, ok := parseHostPaste(event.Text); ok && !isPartialBareHostPaste(endpoint, address) {
			state.applyHostPaste(endpoint)
			next := app.TextStateOf(address)
			next.Redraw = true
			return next, nil
		}
	}
	event.Apply(address)
	return app.TextStateOf(address), nil
}

// Both the keyboard and native edit menu deliver TextPaste to the name field.
// A pasted endpoint fills the form instead of landing in the name as text; a
// pasted name stays a name.
func (state *State) hostLabelTextEvent(event app.TextEvent) (app.TextState, error) {
	label := &state.editor.label
	if event.Kind == app.TextPaste && state.smartHostPasteEnabled() {
		if endpoint, ok := parseHostPaste(event.Text); ok && hostPasteNamesEndpoint(endpoint) && !isPartialBareHostPaste(endpoint, label) {
			state.applyHostPaste(endpoint)
			next := app.TextStateOf(label)
			next.Redraw = true
			return next, nil
		}
	}
	event.Apply(label)
	return app.TextStateOf(label), nil
}

// A bare address can be a fragment when the user selected only part of the field.
func isPartialBareHostPaste(endpoint hostPaste, address *text.Editor) bool {
	if endpoint.scheme != "" || endpoint.user != "" || endpoint.hasPort {
		return false
	}
	selected := address.Selection()
	return selected.Start < selected.End && (selected.Start > 0 || selected.End < address.RuneCount())
}

func (state *State) applyHostPaste(endpoint hostPaste) {
	editor := &state.editor
	port := editor.port.String()
	current := editor.connectionType()
	if target := hostPasteConnection(endpoint, current); target != current {
		editor.connection = target
		editor.applyConnection(current)
	}
	if !endpoint.hasPort {
		port = defaultPortText(editor.protocol)
	} else if endpoint.port != 0 {
		port = strconv.Itoa(int(endpoint.port))
	}

	editor.address.SetSelection(text.Range{End: editor.address.RuneCount()})
	editor.address.Paste(endpoint.address)
	replaceHostPasteField(&editor.port, port)
	if endpoint.user != "" && editor.protocol != protocolTelnet {
		replaceHostPasteField(&editor.user, endpoint.user)
	}
	label := editor.label.String()
	if strings.TrimSpace(label) == "" || label == editor.autoPasteLabel {
		label = endpoint.address
		if endpoint.user != "" {
			label = endpoint.user + "@" + label
		}
		editor.autoPasteLabel = label
		replaceHostPasteField(&editor.label, label)
	}
	state.dialogError = ""
}

func replaceHostPasteField(editor *text.Editor, value string) {
	if editor.String() != value {
		editor.SetSelection(text.Range{End: editor.RuneCount()})
		editor.Paste(value)
	}
}
