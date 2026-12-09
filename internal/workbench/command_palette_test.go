package workbench

import (
	"fmt"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/text"
)

func TestCommandPaletteIdentitiesAreItsOwn(t *testing.T) {
	// The palette's controls and its entries are names in a place of its own, so
	// nothing else answers to them, and an entry the palette cannot list has none.
	for _, id := range []gfx.ID{hitCommandPalette, hitCommandPaletteDismiss, hitCommandPaletteClose, hitCommandPaletteSearch, hitCommandPaletteItems.At(0), hitCommandPaletteItems.At(commandPaletteVisibleRows - 1)} {
		if !tree.Within(id.Scope(), commandPaletteHits) {
			t.Fatalf("identity %s is outside the palette's place", tree.Text(id))
		}
	}
}

// clickCommandPaletteClose paints the open palette and clicks the dialog's close
// button in an event pass, as the window does.
func clickCommandPaletteClose(t testing.TB, state *State) {
	t.Helper()
	size := gfx.Size{Width: 1400, Height: 900}
	var canvas gfx.Canvas
	state.Paint(&canvas, size)
	var close gfx.ID
	for _, hit := range canvas.Hits() {
		if hit.Label == "Close dialog" && !hit.ID.IsZero() {
			close = hit.ID
			break
		}
	}
	if close.IsZero() {
		t.Fatal("the palette dialog has no close button")
	}
	canvas.Reset()
	canvas.BeginEventPass(close, gfx.ClickInfo{})
	state.Paint(&canvas, size)
	canvas.EndEventPass()
	if state.modal != modalNone {
		t.Fatalf("the close button left modal %d", state.modal)
	}
}

// TestCommandPaletteEventPassTypesAndActivatesARow drives the palette the way
// the window does: the workbench page owns the search field, the event pass of a
// click focuses it, typing filters the page-declared rows, and the event pass of
// a press on a row runs the command.
func TestCommandPaletteEventPassTypesAndActivatesARow(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.Click(hitCommandPalette)
	size := gfx.Size{Width: 1400, Height: 900}
	var canvas gfx.Canvas
	state.Paint(&canvas, size)
	if got := canvas.InitialFocus(); got != hitCommandPaletteSearch {
		t.Fatalf("initial focus = %s, want the palette search", tree.Text(got))
	}
	// The field is the workbench page's: it serves the platform editor, bound to
	// the palette's own text.
	input := state.chrome.windowPage.TextInput(app.TextInputContext{ID: hitCommandPaletteSearch})
	if input == nil || input.Editor != &state.commandPalette.search {
		t.Fatalf("the page does not serve the palette's search field: %+v", input)
	}
	app.TextEvent{Kind: app.TextInsert, Text: "settings"}.Apply(input.Editor)
	state.refreshCommandPalette()
	canvas.Reset()
	state.Paint(&canvas, size)
	row, ok := hitByID(&canvas, hitCommandPaletteItems.At(0))
	if !ok || row.Label != state.messages.NavSettings {
		t.Fatalf("typed row = %+v, ok=%v", row, ok)
	}
	canvas.Reset()
	canvas.BeginEventPass(row.ID, gfx.ClickInfo{})
	state.Paint(&canvas, size)
	canvas.EndEventPass()
	canvas.RunAfterPaint()
	if state.modal != modalNone || state.activeSection != sectionSettings {
		t.Fatalf("row activation left modal=%d section=%d", state.modal, state.activeSection)
	}
}

// TestCommandPaletteDismissesFromItsBackdrop presses the window outside the
// dialog, which the page's Dialog reports as a dismissal.
func TestCommandPaletteDismissesFromItsBackdrop(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.Click(hitCommandPalette)
	size := gfx.Size{Width: 1400, Height: 900}
	var canvas gfx.Canvas
	state.Paint(&canvas, size)
	var backdrop gfx.ID
	for _, hit := range canvas.Hits() {
		if hit.Backdrop && !hit.ID.IsZero() {
			backdrop = hit.ID
			break
		}
	}
	if backdrop.IsZero() {
		t.Fatal("the palette dialog has no backdrop")
	}
	canvas.Reset()
	canvas.BeginEventPass(backdrop, gfx.ClickInfo{})
	state.Paint(&canvas, size)
	canvas.EndEventPass()
	if state.modal != modalNone {
		t.Fatalf("the backdrop left modal %d", state.modal)
	}
}

func TestCommandPaletteFiltersAndExecutesCommands(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.Click(hitCommandPalette)
	if state.modal != modalCommandPalette || state.EditorFor(hitCommandPaletteSearch) == nil {
		t.Fatal("command palette did not open with a native text editor")
	}
	app.TextEvent{Kind: app.TextInsert, Text: "settings"}.Apply(state.EditorFor(hitCommandPaletteSearch))
	var canvas gfx.Canvas
	state.Paint(&canvas, gfx.Size{Width: 1400, Height: 900})
	if len(state.commandPalette.visible) != 1 {
		t.Fatalf("visible commands = %d", len(state.commandPalette.visible))
	}
	if hit, ok := hitByID(&canvas, hitCommandPaletteItems.At(0)); !ok || hit.Label != state.messages.NavSettings {
		t.Fatalf("settings command hit = %+v, ok=%v", hit, ok)
	}
	result := state.Key(gfx.KeyEvent{Target: hitCommandPaletteSearch, Key: gfx.KeyEnter})
	if !result.Handled || state.modal != modalNone || state.activeSection != sectionSettings {
		t.Fatalf("execute result=%+v modal=%d section=%d", result, state.modal, state.activeSection)
	}
}

// TestCommandPaletteListsEverySidebarPage guards the promise the sidebar's
// settings row makes: hiding a page takes away only its row, never its way in
// from the command palette. The monitor page once had no entry here, so typing
// its name found nothing.
func TestCommandPaletteListsEverySidebarPage(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.Click(hitCommandPalette)
	palette := &state.commandPalette
	for _, page := range sidebarPages {
		label := state.navPageLabel(page.page)
		listed := false
		for _, entry := range palette.entries {
			if entry.target == page.id {
				listed = true
				break
			}
		}
		if !listed {
			t.Fatalf("the command palette does not list the %q page", label)
		}
		// Typing the name the sidebar shows finds the same page here.
		palette.search = text.Editor{}
		app.TextEvent{Kind: app.TextInsert, Text: label}.Apply(state.EditorFor(hitCommandPaletteSearch))
		state.refreshCommandPalette()
		found := false
		for _, index := range palette.visible {
			if palette.entries[index].target == page.id {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("typing %q does not find its page", label)
		}
	}
	palette.search = text.Editor{}
	state.refreshCommandPalette()
	state.Click(hitCommandPaletteItems.At(commandPaletteRow(t, state, hitDashboard)))
	if state.modal != modalNone || state.activeSection != sectionDashboard {
		t.Fatalf("the monitor command left modal=%d section=%d", state.modal, state.activeSection)
	}
}

func TestCommandPaletteKeyboardNavigationAndSessionSwitch(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.sessions = append(state.sessions,
		Session{ID: 1, Title: "Alpha", restored: true},
		Session{ID: 2, Title: "Beta", restored: true},
	)
	state.activeSessionID = 1
	state.nextSessionID = 3
	state.Click(hitCommandPalette)
	app.TextEvent{Kind: app.TextInsert, Text: "Beta"}.Apply(state.EditorFor(hitCommandPaletteSearch))
	state.refreshCommandPalette()
	if len(state.commandPalette.visible) != 1 {
		t.Fatalf("visible session commands = %d", len(state.commandPalette.visible))
	}
	result := state.Key(gfx.KeyEvent{Target: hitCommandPaletteItems.At(0), Key: gfx.KeyEnter})
	if !result.Handled || state.activeSessionID != 2 || state.activeSection != sectionTerminal || state.modal != modalNone {
		t.Fatalf("session switch result=%+v active=%d section=%d modal=%d", result, state.activeSessionID, state.activeSection, state.modal)
	}
}

func TestCommandPaletteShortcutOpensFromTerminal(t *testing.T) {
	state := newTestState(t, testOptions(t))
	result := state.Shortcut(gfx.KeyEvent{Text: "p", Modifiers: keymap.Primary | gfx.ModifierShift})
	if !result.Handled || !result.Repaint || result.Focus != hitCommandPaletteSearch || state.modal != modalCommandPalette {
		t.Fatalf("shortcut result=%+v modal=%d", result, state.modal)
	}
}

func TestNewWindowCommandAndShortcutUseTheHostLifecycle(t *testing.T) {
	opened := 0
	options := testOptions(t)
	options.NewWindow = func() error { opened++; return nil }
	state := newTestState(t, options)
	state.Click(hitCommandPalette)
	app.TextEvent{Kind: app.TextInsert, Text: "new window"}.Apply(state.EditorFor(hitCommandPaletteSearch))
	state.refreshCommandPalette()
	if len(state.commandPalette.visible) != 1 {
		t.Fatalf("visible commands = %d", len(state.commandPalette.visible))
	}
	state.Key(gfx.KeyEvent{Target: hitCommandPaletteSearch, Key: gfx.KeyEnter})
	if opened != 1 {
		t.Fatalf("palette opened %d windows", opened)
	}
	result := state.Shortcut(gfx.KeyEvent{Text: "n", Modifiers: keymap.Primary | gfx.ModifierShift})
	if !result.Handled || opened != 2 {
		t.Fatalf("shortcut result=%+v opened=%d", result, opened)
	}
}

func TestCommandPalettePaintDoesNotAllocateOnceWarm(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.Click(hitCommandPalette)
	app.TextEvent{Kind: app.TextInsert, Text: "SET"}.Apply(state.EditorFor(hitCommandPaletteSearch))
	var canvas gfx.Canvas
	size := gfx.Size{Width: 1400, Height: 900}
	state.Paint(&canvas, size)
	if allocations := testing.AllocsPerRun(100, func() {
		canvas.Reset()
		state.Paint(&canvas, size)
	}); allocations != 0 {
		t.Fatalf("command palette paint allocations = %v", allocations)
	}
	if _, scheduled := canvas.NextFrame(); scheduled {
		t.Fatal("idle command palette scheduled another frame")
	}
}

func BenchmarkPaintCommandPalette(b *testing.B) {
	state := newTestState(b, testOptions(b))
	state.Click(hitCommandPalette)
	app.TextEvent{Kind: app.TextInsert, Text: "set"}.Apply(state.EditorFor(hitCommandPaletteSearch))
	var canvas gfx.Canvas
	size := gfx.Size{Width: 1400, Height: 900}
	state.Paint(&canvas, size)
	b.ReportAllocs()
	for b.Loop() {
		canvas.Reset()
		state.Paint(&canvas, size)
	}
}

func TestCommandPaletteReachesEntriesBelowTheTenRowsItShows(t *testing.T) {
	state := newTestState(t, testOptions(t))
	// With a session open the palette lists its commands too: more than ten.
	for id := uint32(1); id <= 3; id++ {
		state.sessions = append(state.sessions, Session{ID: id, Title: "Box", restored: true})
	}
	state.activeSessionID, state.nextSessionID = 1, 4
	state.Click(hitCommandPalette)
	var canvas gfx.Canvas
	state.Paint(&canvas, gfx.Size{Width: 1400, Height: 900})
	total := len(state.commandPalette.visible)
	if total <= commandPaletteVisibleRows {
		t.Fatalf("only %d entries; the test needs more than the %d rows shown", total, commandPaletteVisibleRows)
	}
	last := hitCommandPaletteItems.At(total - 1)
	if _, ok := hitByID(&canvas, hitCommandPaletteItems.At(commandPaletteVisibleRows)); ok {
		t.Fatal("an eleventh row is painted before anything scrolled")
	}
	result := state.Key(gfx.KeyEvent{Target: hitCommandPaletteItems.At(0), Key: gfx.KeyEnd})
	if !result.Handled || result.Focus != last {
		t.Fatalf("End: %+v, want focus on the last visible row %v", result, last)
	}
	canvas.Reset()
	state.Paint(&canvas, gfx.Size{Width: 1400, Height: 900})
	hit, ok := hitByID(&canvas, last)
	if !ok || state.commandPalette.selected != total-1 {
		t.Fatalf("after End: last row painted %v, selected %d of %d", ok, state.commandPalette.selected, total)
	}
	if want := state.commandPalette.entries[state.commandPalette.visible[total-1]].label; hit.Label != want {
		t.Fatalf("the last row is %q, want the last entry %q", hit.Label, want)
	}
	// The wheel moves the list back, and a click on a row runs the entry that row shows.
	if r := state.Scroll(gfx.ScrollEvent{DeltaY: -1000, Target: hitCommandPaletteItems.At(0)}); !r.Repaint || state.commandPalette.scroll != 0 {
		t.Fatalf("wheel up: %+v scroll=%g", r, state.commandPalette.scroll)
	}
	state.Scroll(gfx.ScrollEvent{DeltaY: 1000})
	state.Click(last)
	if state.modal != modalNone || state.activeSessionID != 3 {
		t.Fatalf("clicking the last row: modal=%d active session %d, want the last session", state.modal, state.activeSessionID)
	}
}

func TestCommandPalettePointerHoverAndLeaveRetainsSelection(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.Click(hitCommandPalette)
	if state.commandPalette.selected != 0 {
		t.Fatalf("initial selected = %d, want 0", state.commandPalette.selected)
	}
	settingsRow := commandPaletteRow(t, state, hitSettings)

	// Moving pointer over Settings.
	settingsHit := hitCommandPaletteItems.At(settingsRow)
	result := state.Pointer(gfx.PointerEvent{Kind: gfx.PointerMove, Target: settingsHit})
	if !result.Handled || !result.Repaint || state.commandPalette.selected != settingsRow {
		t.Fatalf("hover over settings: result=%+v selected=%d row=%d", result, state.commandPalette.selected, settingsRow)
	}

	// Moving pointer away (e.g. back to search field or outside the list).
	state.Pointer(gfx.PointerEvent{Kind: gfx.PointerMove, Target: hitCommandPaletteSearch})
	if state.commandPalette.selected != settingsRow {
		t.Fatalf("after pointer leaves, selected = %d, want it to stay on %d", state.commandPalette.selected, settingsRow)
	}

	// Pressing Enter from the search input should execute the selected item (Settings), not item 0 (Hosts).
	res := state.Key(gfx.KeyEvent{Target: hitCommandPaletteSearch, Key: gfx.KeyEnter})
	if !res.Handled || state.modal != modalNone || state.activeSection != sectionSettings {
		t.Fatalf("enter after hover: res=%+v modal=%d section=%d (want settings)", res, state.modal, state.activeSection)
	}
}

func TestCommandPaletteArrowKeysFromSearchInput(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.Click(hitCommandPalette)
	settingsRow := commandPaletteRow(t, state, hitSettings)

	var canvas gfx.Canvas
	state.Paint(&canvas, gfx.Size{Width: 1400, Height: 900})
	searchHit, ok := hitByID(&canvas, hitCommandPaletteSearch)
	if !ok || !searchHit.NavigationKeys || hitText(&canvas, &searchHit).Placement != nil {
		t.Fatalf("search field hit = %+v, want NavigationKeys=true and Placement=nil", searchHit)
	}

	// Pressing Down from the search box navigates to the next item while keeping focus on the search field.
	result := state.Key(gfx.KeyEvent{Target: hitCommandPaletteSearch, Key: gfx.KeyDown})
	if !result.Handled || !result.Repaint || result.Focus != hitCommandPaletteSearch || state.commandPalette.selected != 1 {
		t.Fatalf("down from search: result=%+v selected=%d", result, state.commandPalette.selected)
	}

	// Pressing Up navigates back to item 0.
	result = state.Key(gfx.KeyEvent{Target: hitCommandPaletteSearch, Key: gfx.KeyUp})
	if !result.Handled || !result.Repaint || result.Focus != hitCommandPaletteSearch || state.commandPalette.selected != 0 {
		t.Fatalf("up from search: result=%+v selected=%d", result, state.commandPalette.selected)
	}

	// Navigate to Settings using down arrows.
	for i := 0; i < settingsRow; i++ {
		state.Key(gfx.KeyEvent{Target: hitCommandPaletteSearch, Key: gfx.KeyDown})
	}
	if state.commandPalette.selected != settingsRow {
		t.Fatalf("after %d down arrows: selected=%d, want %d", settingsRow, state.commandPalette.selected, settingsRow)
	}

	// Press Enter to execute Settings.
	res := state.Key(gfx.KeyEvent{Target: hitCommandPaletteSearch, Key: gfx.KeyEnter})
	if !res.Handled || state.modal != modalNone || state.activeSection != sectionSettings {
		t.Fatalf("enter after arrow navigation: res=%+v modal=%d section=%d (want settings)", res, state.modal, state.activeSection)
	}
}

func TestCommandPalettePointerDownDoesNotConsumePress(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.Click(hitCommandPalette)
	settingsRow := commandPaletteRow(t, state, hitSettings)

	// Pointer down on Settings must not be consumed as handled, so click can fire.
	down := state.Pointer(gfx.PointerEvent{Kind: gfx.PointerDown, Button: gfx.PointerButtonPrimary, Target: hitCommandPaletteItems.At(settingsRow)})
	if down.Handled {
		t.Fatalf("pointer down handled=%v, want false so click can be delivered", down.Handled)
	}

	// Click on Settings executes it.
	state.Click(hitCommandPaletteItems.At(settingsRow))
	if state.modal != modalNone || state.activeSection != sectionSettings {
		t.Fatalf("click modal=%d section=%d, want sectionSettings", state.modal, state.activeSection)
	}
}

func TestCommandPaletteDriverRetainsNativeTextEditing(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.Click(hitCommandPalette)

	var nativeInput app.TextInput
	driver, err := app.NewDriver(app.Config{
		Title: "cmd palette driver", Width: 1400, Height: 900, Tree: Tree(),
		Paint: state.Paint, OnPointer: state.Pointer, OnKey: state.Key,
		TextInput: func(context app.TextInputContext) *app.TextInput {
			if editor := state.EditorFor(context.ID); editor != nil {
				nativeInput = app.TextInput{Editor: editor, NavigationKeys: context.NavigationKeys}
				return &nativeInput
			}
			return nil
		},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()

	// Type abcdef into the search field.
	if err := driver.Type("abcdef"); err != nil {
		t.Fatal(err)
	}
	if got := state.EditorFor(hitCommandPaletteSearch).String(); got != "abcdef" {
		t.Fatalf("search value = %q, want abcdef", got)
	}

	// Press Home: native editor moves caret to 0.
	if err := driver.Key(gfx.KeyHome, 0); err != nil {
		t.Fatal(err)
	}
	if caret := state.EditorFor(hitCommandPaletteSearch).Selection(); caret != (text.Range{Start: 0, End: 0}) {
		t.Fatalf("after Home: caret = %+v, want 0", caret)
	}

	// Select all and delete to restore full list.
	if _, err := driver.Shortcut('a'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatal(err)
	}
	if got := state.EditorFor(hitCommandPaletteSearch).String(); got != "" {
		t.Fatalf("search value after delete = %q, want empty", got)
	}

	// Press Down: reaches the application to navigate command palette items.
	if err := driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	if state.commandPalette.selected != 1 {
		t.Fatalf("after Down: selected = %d, want 1", state.commandPalette.selected)
	}
}

func TestCommandPaletteTabFocusAndHoverEnterExecutesHoveredChoice(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.Click(hitCommandPalette)
	if state.commandPalette.selected != 0 {
		t.Fatalf("initial selected = %d, want 0", state.commandPalette.selected)
	}

	firstItem := hitCommandPaletteItems.At(0)
	settingsRow := commandPaletteRow(t, state, hitSettings)
	settingsHit := hitCommandPaletteItems.At(settingsRow)

	// Hover pointer over Settings.
	hoverRes := state.Pointer(gfx.PointerEvent{Kind: gfx.PointerMove, Target: settingsHit})
	if !hoverRes.Handled || state.commandPalette.selected != settingsRow {
		t.Fatalf("hover over settings: result=%+v selected=%d row=%d", hoverRes, state.commandPalette.selected, settingsRow)
	}

	// Paint canvas with focus still on item 0 (as when Tab focused it).
	var canvas gfx.Canvas
	canvas.SetInteraction(gfx.ID{}, gfx.ID{}, firstItem, true)
	state.Paint(&canvas, gfx.Size{Width: 1400, Height: 900})

	// Enter with target=firstItem must execute the hovered item (Settings, 5), not item 0.
	enterRes := state.Key(gfx.KeyEvent{Target: firstItem, Key: gfx.KeyEnter})
	if !enterRes.Handled || state.modal != modalNone || state.activeSection != sectionSettings {
		t.Fatalf("enter after hover: enterRes=%+v modal=%d section=%d (want settings)", enterRes, state.modal, state.activeSection)
	}
}

func TestCommandPaletteMoveWheelRepaintEnterOnLongList(t *testing.T) {
	state := newTestState(t, testOptions(t))
	for id := uint32(1); id <= 5; id++ {
		state.sessions = append(state.sessions, Session{ID: id, Title: fmt.Sprintf("Server %d", id), restored: true})
	}
	state.activeSessionID, state.nextSessionID = 1, 6
	state.Click(hitCommandPalette)
	settingsRow := commandPaletteRow(t, state, hitSettings)
	scrollRows := settingsRow - 2

	var canvas gfx.Canvas
	state.Paint(&canvas, gfx.Size{Width: 1400, Height: 900})
	if len(state.commandPalette.visible) <= commandPaletteVisibleRows {
		t.Fatalf("entries = %d, want > %d", len(state.commandPalette.visible), commandPaletteVisibleRows)
	}

	// 1. Move: pointer hovers over slot 2
	slot2 := hitCommandPaletteItems.At(2)
	moveRes := state.Pointer(gfx.PointerEvent{Kind: gfx.PointerMove, Target: slot2})
	if !moveRes.Handled || state.commandPalette.selected != 2 {
		t.Fatalf("move: result=%+v selected=%d, want 2", moveRes, state.commandPalette.selected)
	}

	// 2. Scroll Settings under the pointer, which stays over slot 2.
	scrollRes := state.Scroll(gfx.ScrollEvent{DeltaY: float32(34 * scrollRows), Target: slot2, X: state.commandPalette.listRect.X + 10, Y: state.commandPalette.listRect.Y + 2*34 + 15})
	if !scrollRes.Handled || !scrollRes.Repaint {
		t.Fatalf("scroll: result=%+v", scrollRes)
	}
	if state.commandPalette.scroll != float32(34*scrollRows) {
		t.Fatalf("after scroll: scroll=%g, want %d", state.commandPalette.scroll, 34*scrollRows)
	}
	wantSelected := settingsRow
	if state.commandPalette.selected != wantSelected {
		t.Fatalf("after wheel: selected=%d, want %d", state.commandPalette.selected, wantSelected)
	}

	// 3. Repaint
	canvas.Reset()
	state.Paint(&canvas, gfx.Size{Width: 1400, Height: 900})

	// 4. Enter executes Settings, the row under the pointer.
	keyRes := state.Key(gfx.KeyEvent{Target: slot2, Key: gfx.KeyEnter})
	if !keyRes.Handled || state.modal != modalNone || state.activeSection != sectionSettings {
		t.Fatalf("enter: res=%+v modal=%d section=%d", keyRes, state.modal, state.activeSection)
	}
}

// TestCommandPaletteOffersPaneMaximizeOnlyInASplit covers the single-pane case:
// setPaneMaximized is a no-op there, so the palette must not offer a command
// that silently does nothing.
func TestCommandPaletteOffersPaneMaximizeOnlyInASplit(t *testing.T) {
	world, options := newSharingWorld(t)
	state := newTestState(t, options)
	world.connectFirst(t, state)
	state.rebuildCommandPalette()
	if paletteLists(state, state.messages.PaneMaximizeToggle) {
		t.Fatal("a single pane offered pane maximize")
	}
	state.Click(hitPaneSplitHorizontal)
	state.rebuildCommandPalette()
	if !paletteLists(state, state.messages.PaneMaximizeToggle) {
		t.Fatal("a split did not offer pane maximize")
	}
}

// TestCommandPaletteConnectsASavedHostFoundBySearch covers the new-tab picker's
// promise reaching the command palette too: an address already saved connects
// with one Enter, and is never offered again as a new host.
func TestCommandPaletteConnectsASavedHostFoundBySearch(t *testing.T) {
	world, options := newWorld(t)
	state := newTestState(t, options)
	state.Click(hitCommandPalette)
	host := state.hosts[0]
	app.TextEvent{Kind: app.TextInsert, Text: host.Address}.Apply(state.EditorFor(hitCommandPaletteSearch))
	state.refreshCommandPalette()
	palette := &state.commandPalette
	found := false
	for _, index := range palette.visible {
		switch palette.entries[index].target {
		case hitCommandPaletteNewHost:
			t.Fatalf("the saved address %q was offered as a new host", host.Address)
		case hitConnectPickList.At(int(host.ID)):
			found = true
		}
	}
	if !found {
		t.Fatalf("searching %q did not find the saved host", host.Address)
	}
	result := state.Key(gfx.KeyEvent{Target: hitCommandPaletteSearch, Key: gfx.KeyEnter})
	if !result.Handled || state.modal != modalNone {
		t.Fatalf("connecting result=%+v modal=%d", result, state.modal)
	}
	if len(world.configs) != 1 {
		t.Fatalf("the palette dialed %d connections, want one", len(world.configs))
	}
	session, ok := state.sessionByIDPointer(state.activeSessionID)
	if !ok || session.HostID != host.ID || state.activeSection != sectionTerminal {
		t.Fatalf("active session %+v ok=%v section=%d", session, ok, state.activeSection)
	}
}

// TestCommandPaletteOpensAPrefilledHostFormForANewAddress covers the other half:
// an unsaved endpoint is not dialed directly. It opens the host form filled in,
// and the user saves it as a new host.
func TestCommandPaletteOpensAPrefilledHostFormForANewAddress(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.Click(hitCommandPalette)
	app.TextEvent{Kind: app.TextInsert, Text: "deploy@new.example.com:2222"}.Apply(state.EditorFor(hitCommandPaletteSearch))
	state.refreshCommandPalette()
	palette := &state.commandPalette
	if len(palette.visible) == 0 {
		t.Fatal("typing a new address offered nothing")
	}
	if entry := palette.entries[palette.visible[0]]; entry.target != hitCommandPaletteNewHost {
		t.Fatalf("first row target = %d, want the new-host entry", entry.target)
	}
	result := state.Key(gfx.KeyEvent{Target: hitCommandPaletteSearch, Key: gfx.KeyEnter})
	if !result.Handled || state.modal != modalNewHost || state.hostDialogMode != hostDialogAdd {
		t.Fatalf("Enter modal=%d mode=%d result=%+v", state.modal, state.hostDialogMode, result)
	}
	if got := state.editor.address.String(); got != "new.example.com" {
		t.Fatalf("form address = %q", got)
	}
	if got := state.editor.user.String(); got != "deploy" {
		t.Fatalf("form user = %q", got)
	}
	if got := state.editor.port.String(); got != "2222" {
		t.Fatalf("form port = %q", got)
	}
	state.Click(hitDialogSubmit)
	if state.modal != modalNone {
		t.Fatalf("saving the prefilled host left modal=%d error=%q", state.modal, state.dialogError)
	}
	found := false
	for _, host := range state.hosts {
		if host.Address == "new.example.com" && host.User == "deploy" && host.Port == 2222 {
			found = true
		}
	}
	if !found {
		t.Fatalf("the prefilled host was not saved: %+v", state.hosts)
	}
}

// TestCommandPalettePlainCommandSearchStaysCommands guards the boundary: text
// that is a command word, not an endpoint, must not sprout a new-host row.
func TestCommandPalettePlainCommandSearchStaysCommands(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.Click(hitCommandPalette)
	app.TextEvent{Kind: app.TextInsert, Text: "settings"}.Apply(state.EditorFor(hitCommandPaletteSearch))
	state.refreshCommandPalette()
	palette := &state.commandPalette
	if len(palette.visible) != 1 || palette.entries[palette.visible[0]].target != hitSettings {
		t.Fatalf("settings matches = %+v", palette.visible)
	}
}

// TestCommandPaletteCommandBeatsAHostWithTheSameWords keeps the plain command
// ahead of a host that shares its words: Enter still opens the command.
func TestCommandPaletteCommandBeatsAHostWithTheSameWords(t *testing.T) {
	world, options := newWorld(t)
	hosts := append([]savedHost{}, sampleHosts...)
	hosts = append(hosts, savedHost{Label: "Settings Server", Group: "Servers", Address: "settings.example.com", User: "deploy", Port: 22})
	if err := saveState(options.StatePath, savedState{Hosts: hosts}); err != nil {
		t.Fatal(err)
	}
	state := newTestState(t, options)
	state.Click(hitCommandPalette)
	app.TextEvent{Kind: app.TextInsert, Text: "settings"}.Apply(state.EditorFor(hitCommandPaletteSearch))
	state.refreshCommandPalette()
	palette := &state.commandPalette
	if len(palette.visible) < 2 {
		t.Fatalf("the colliding query matched %d rows, want the command and the host", len(palette.visible))
	}
	if first := palette.entries[palette.visible[0]]; first.target != hitSettings {
		t.Fatalf("the first match target = %d, want the settings command", first.target)
	}
	commandPaletteRow(t, state, hitConnectPickList.At(int(state.hosts[3].ID)))
	state.Key(gfx.KeyEvent{Target: hitCommandPaletteSearch, Key: gfx.KeyEnter})
	if state.modal != modalNone || state.activeSection != sectionSettings {
		t.Fatalf("Enter modal=%d section=%d, want settings", state.modal, state.activeSection)
	}
	if len(world.configs) != 0 {
		t.Fatalf("Enter dialed %d connections, want none", len(world.configs))
	}
}

// TestCommandPaletteImportCommandBeatsAHostWithTheSameWords is the repro the
// review asked for: a host whose label shares the words of a command joins
// after that command, so Enter keeps opening the command and the host stays a
// choice below it.
func TestCommandPaletteImportCommandBeatsAHostWithTheSameWords(t *testing.T) {
	world, options := newWorld(t)
	options.OpenFiles = func(app.OpenFileOptions) ([]string, error) { return nil, app.ErrCanceled }
	hosts := append([]savedHost{}, sampleHosts...)
	hosts = append(hosts, savedHost{Label: "Import SSH Config server", Address: "import.example.com", User: "deploy", Port: 22})
	if err := saveState(options.StatePath, savedState{Hosts: hosts}); err != nil {
		t.Fatal(err)
	}
	state := newTestState(t, options)
	state.Click(hitCommandPalette)
	app.TextEvent{Kind: app.TextInsert, Text: "import ssh config"}.Apply(state.EditorFor(hitCommandPaletteSearch))
	state.refreshCommandPalette()
	palette := &state.commandPalette
	if len(palette.visible) < 2 {
		t.Fatalf("the colliding query matched %d rows, want the command and the host", len(palette.visible))
	}
	if first := palette.entries[palette.visible[0]]; first.target != hitImportSSHConfig {
		t.Fatalf("the first match target = %d, want the import command", first.target)
	}
	commandPaletteRow(t, state, hitConnectPickList.At(int(state.hosts[3].ID)))
	state.Key(gfx.KeyEvent{Target: hitCommandPaletteSearch, Key: gfx.KeyEnter})
	if state.status != state.messages.SSHConfigImportCanceled {
		t.Fatalf("Enter status = %q, want the canceled import", state.status)
	}
	if len(world.configs) != 0 {
		t.Fatalf("Enter dialed %d connections, want none", len(world.configs))
	}
}

// TestCommandPaletteSessionSwitchBeatsAHostWithTheSameWords covers the switch
// commands, which come after the tool commands: a host named like a switch
// command must not take the switch's Enter either.
func TestCommandPaletteSessionSwitchBeatsAHostWithTheSameWords(t *testing.T) {
	world, options := newWorld(t)
	hosts := append([]savedHost{}, sampleHosts...)
	hosts = append(hosts, savedHost{Label: "Switch to Production server", Address: "switch.example.com", User: "deploy", Port: 22})
	if err := saveState(options.StatePath, savedState{Hosts: hosts}); err != nil {
		t.Fatal(err)
	}
	state := newTestState(t, options)
	state.sessions = append(state.sessions,
		Session{ID: 1, Title: "Alpha", restored: true},
		Session{ID: 2, Title: "Production server", restored: true},
	)
	state.activeSessionID, state.nextSessionID = 1, 3
	state.Click(hitCommandPalette)
	app.TextEvent{Kind: app.TextInsert, Text: "switch to Production"}.Apply(state.EditorFor(hitCommandPaletteSearch))
	state.refreshCommandPalette()
	palette := &state.commandPalette
	if len(palette.visible) < 2 {
		t.Fatalf("the colliding query matched %d rows, want the switch command and the host", len(palette.visible))
	}
	if first := palette.entries[palette.visible[0]]; first.target != hitCommandSessionList.At(2) {
		t.Fatalf("the first match target = %d, want the session switch", first.target)
	}
	commandPaletteRow(t, state, hitConnectPickList.At(int(state.hosts[3].ID)))
	state.Key(gfx.KeyEvent{Target: hitCommandPaletteSearch, Key: gfx.KeyEnter})
	if state.activeSessionID != 2 {
		t.Fatalf("activeSessionID = %d, want the switched session", state.activeSessionID)
	}
	if len(world.configs) != 0 {
		t.Fatalf("Enter dialed %d connections, want none", len(world.configs))
	}
}

// TestCommandPaletteFindsASavedHostByItsURI covers a writing of a saved
// endpoint the substring search cannot see: the scheme makes the query parse
// as an endpoint, and the destination rule says it is the saved host.
func TestCommandPaletteFindsASavedHostByItsURI(t *testing.T) {
	world, options := newWorld(t)
	state := newTestState(t, options)
	state.Click(hitCommandPalette)
	host := state.hosts[0]
	app.TextEvent{Kind: app.TextInsert, Text: "ssh://" + host.User + "@" + host.Address}.Apply(state.EditorFor(hitCommandPaletteSearch))
	state.refreshCommandPalette()
	palette := &state.commandPalette
	if len(palette.visible) != 1 || palette.entries[palette.visible[0]].target != hitConnectPickList.At(int(host.ID)) {
		t.Fatalf("the saved host's URI found %+v", palette.visible)
	}
	result := state.Key(gfx.KeyEvent{Target: hitCommandPaletteSearch, Key: gfx.KeyEnter})
	if !result.Handled || len(world.configs) != 1 {
		t.Fatalf("Enter result=%+v dialed=%d", result, len(world.configs))
	}
}

// TestCommandPaletteFindsAnIPv6HostByAnEquivalentWriting covers the address
// part of the destination rule: an IPv6 address saved in one writing is found
// through another, and is never offered as a new host.
func TestCommandPaletteFindsAnIPv6HostByAnEquivalentWriting(t *testing.T) {
	world, options := newWorld(t)
	hosts := append([]savedHost{}, sampleHosts...)
	hosts = append(hosts, savedHost{Label: "v6", Address: "2001:db8::1", User: "deploy", Port: 22})
	if err := saveState(options.StatePath, savedState{Hosts: hosts}); err != nil {
		t.Fatal(err)
	}
	state := newTestState(t, options)
	state.Click(hitCommandPalette)
	host := state.hosts[3]
	app.TextEvent{Kind: app.TextInsert, Text: "ssh://deploy@[2001:0db8:0000::1]:22"}.Apply(state.EditorFor(hitCommandPaletteSearch))
	state.refreshCommandPalette()
	palette := &state.commandPalette
	if len(palette.visible) != 1 || palette.entries[palette.visible[0]].target != hitConnectPickList.At(int(host.ID)) {
		t.Fatalf("the equivalent IPv6 writing found %+v", palette.visible)
	}
	result := state.Key(gfx.KeyEvent{Target: hitCommandPaletteSearch, Key: gfx.KeyEnter})
	if !result.Handled || len(world.configs) != 1 {
		t.Fatalf("Enter result=%+v dialed=%d", result, len(world.configs))
	}
}

// TestCommandPalettePrefillsANewAddressAHostsTextMerelyContains guards the
// offer's boundary: a saved host the query's text runs through is a result of
// the search, but only an endpoint saved exactly keeps a typed address from
// its form, and the form stays what Enter does for the address.
func TestCommandPalettePrefillsANewAddressAHostsTextMerelyContains(t *testing.T) {
	options := testOptions(t)
	hosts := append([]savedHost{}, sampleHosts...)
	hosts = append(hosts, savedHost{Label: "old-new", Address: "old-new.example.com", User: "deploy", Port: 22})
	if err := saveState(options.StatePath, savedState{Hosts: hosts}); err != nil {
		t.Fatal(err)
	}
	state := newTestState(t, options)
	state.Click(hitCommandPalette)
	app.TextEvent{Kind: app.TextInsert, Text: "new.example.com"}.Apply(state.EditorFor(hitCommandPaletteSearch))
	state.refreshCommandPalette()
	palette := &state.commandPalette
	if len(palette.visible) != 2 {
		t.Fatalf("the query matched %d rows, want the form offer and the old host", len(palette.visible))
	}
	if first := palette.entries[palette.visible[0]]; first.target != hitCommandPaletteNewHost {
		t.Fatalf("the first row target = %d, want the form offer", first.target)
	}
	commandPaletteRow(t, state, hitConnectPickList.At(int(state.hosts[3].ID)))
	state.Key(gfx.KeyEvent{Target: hitCommandPaletteSearch, Key: gfx.KeyEnter})
	if state.modal != modalNewHost || state.editor.address.String() != "new.example.com" {
		t.Fatalf("Enter modal=%d address=%q", state.modal, state.editor.address.String())
	}
}

// TestCommandPaletteExactEndpointBeatsAHostItsTextMatches covers the order the
// results read in: the host the typed endpoint names comes before a host whose
// label merely contains the query's text, and Enter dials the named one.
func TestCommandPaletteExactEndpointBeatsAHostItsTextMatches(t *testing.T) {
	world, options := newWorld(t)
	hosts := append([]savedHost{}, sampleHosts...)
	hosts = append(hosts, savedHost{Label: "ssh://deploy@prod.example.com mirror", Address: "mirror.example.com", User: "deploy", Port: 22})
	if err := saveState(options.StatePath, savedState{Hosts: hosts}); err != nil {
		t.Fatal(err)
	}
	state := newTestState(t, options)
	state.Click(hitCommandPalette)
	app.TextEvent{Kind: app.TextInsert, Text: "ssh://deploy@prod.example.com"}.Apply(state.EditorFor(hitCommandPaletteSearch))
	state.refreshCommandPalette()
	palette := &state.commandPalette
	if len(palette.visible) != 2 {
		t.Fatalf("the URI matched %d rows, want the named host and the text match", len(palette.visible))
	}
	if first := palette.entries[palette.visible[0]]; first.target != hitConnectPickList.At(int(state.hosts[0].ID)) {
		t.Fatalf("the first row target = %d, want the host the endpoint names", first.target)
	}
	if second := palette.entries[palette.visible[1]]; second.target != hitConnectPickList.At(int(state.hosts[3].ID)) {
		t.Fatalf("the second row target = %d, want the text match", second.target)
	}
	state.Key(gfx.KeyEvent{Target: hitCommandPaletteSearch, Key: gfx.KeyEnter})
	if len(world.configs) != 1 || world.configs[0].Host != "prod.example.com" {
		t.Fatalf("Enter dialed %+v, want prod.example.com", world.configs)
	}
}

// TestCommandPaletteKeepsEveryHostOfTheSameEndpoint covers one destination
// saved under several names: the typed endpoint lists each of them, not only
// the first.
func TestCommandPaletteKeepsEveryHostOfTheSameEndpoint(t *testing.T) {
	options := testOptions(t)
	hosts := append([]savedHost{}, sampleHosts...)
	hosts = append(hosts,
		savedHost{Label: "Prod alias A", Address: "prod.example.com", User: "deploy", Port: 22},
		savedHost{Label: "Prod alias B", Address: "prod.example.com", User: "deploy", Port: 22})
	if err := saveState(options.StatePath, savedState{Hosts: hosts}); err != nil {
		t.Fatal(err)
	}
	state := newTestState(t, options)
	state.Click(hitCommandPalette)
	app.TextEvent{Kind: app.TextInsert, Text: "ssh://deploy@prod.example.com"}.Apply(state.EditorFor(hitCommandPaletteSearch))
	state.refreshCommandPalette()
	palette := &state.commandPalette
	if len(palette.visible) != 3 {
		t.Fatalf("the endpoint matched %d rows, want every host of the destination", len(palette.visible))
	}
	want := map[uint32]bool{state.hosts[0].ID: true, state.hosts[3].ID: true, state.hosts[4].ID: true}
	for _, index := range palette.visible {
		target := palette.entries[index].target
		id, ok := target.In(hitConnectPickList)
		if !ok || !want[uint32(id)] {
			t.Fatalf("row %d is not one of the destination's hosts", index)
		}
		delete(want, uint32(id))
	}
	if len(want) != 0 {
		t.Fatalf("hosts %v of the destination are missing", want)
	}
}

// TestCommandPaletteSavedNameBeatsTheNewHostOffer covers a typed name that is a
// saved host's label: the named host comes before the form that would save the
// name as a new address, so Enter connects it.
func TestCommandPaletteSavedNameBeatsTheNewHostOffer(t *testing.T) {
	world, options := newWorld(t)
	state := newTestState(t, options)
	state.Click(hitCommandPalette)
	host := state.hosts[0]
	app.TextEvent{Kind: app.TextInsert, Text: host.Label}.Apply(state.EditorFor(hitCommandPaletteSearch))
	state.refreshCommandPalette()
	palette := &state.commandPalette
	if len(palette.visible) == 0 {
		t.Fatal("typing a saved host's name found nothing")
	}
	if first := palette.entries[palette.visible[0]]; first.target != hitConnectPickList.At(int(host.ID)) {
		t.Fatalf("the first row target = %d, want the saved host", first.target)
	}
	for row, index := range palette.visible {
		if palette.entries[index].target == hitCommandPaletteNewHost && row < 1 {
			t.Fatalf("the new-host offer is ahead of the saved host at row %d", row)
		}
	}
	state.Key(gfx.KeyEvent{Target: hitCommandPaletteSearch, Key: gfx.KeyEnter})
	if state.modal != modalNone {
		t.Fatalf("Enter left modal=%d, want the saved host to connect", state.modal)
	}
	if len(world.configs) != 1 || world.configs[0].Host != host.Address {
		t.Fatalf("Enter dialed %+v, want %s", world.configs, host.Address)
	}
}

// TestCommandPaletteBareAddressKeepsEveryAccountAtTheDestination covers the
// bare-address wildcard: only the address was named, so every saved account at
// it is a match and each keeps its catalog place.
func TestCommandPaletteBareAddressKeepsEveryAccountAtTheDestination(t *testing.T) {
	options := testOptions(t)
	hosts := append([]savedHost{}, sampleHosts...)
	hosts = append(hosts, savedHost{Label: "Prod root", Address: "prod.example.com", User: "", Port: 22})
	if err := saveState(options.StatePath, savedState{Hosts: hosts}); err != nil {
		t.Fatal(err)
	}
	state := newTestState(t, options)
	state.Click(hitCommandPalette)
	app.TextEvent{Kind: app.TextInsert, Text: "prod.example.com"}.Apply(state.EditorFor(hitCommandPaletteSearch))
	state.refreshCommandPalette()
	palette := &state.commandPalette
	if len(palette.visible) != 2 {
		t.Fatalf("the bare address matched %d rows, want both accounts", len(palette.visible))
	}
	if first := palette.entries[palette.visible[0]].target; first != hitConnectPickList.At(int(state.hosts[0].ID)) {
		t.Fatalf("the first match = %d, want the catalog's first account", first)
	}
	if second := palette.entries[palette.visible[1]].target; second != hitConnectPickList.At(int(state.hosts[3].ID)) {
		t.Fatalf("the second match = %d, want the catalog's second account", second)
	}
	for _, index := range palette.visible {
		if palette.entries[index].target == hitCommandPaletteNewHost {
			t.Fatal("a saved address was offered as a new host")
		}
	}
}

// TestCommandPaletteExplicitPortURIKeepsTheDefaultAccount covers the strict end
// of the rule: a URI that names a scheme and a port names the whole
// destination, so only the saved account it writes is a match, not every
// account at that address.
func TestCommandPaletteExplicitPortURIKeepsTheDefaultAccount(t *testing.T) {
	world, options := newWorld(t)
	hosts := append([]savedHost{}, sampleHosts...)
	hosts = append(hosts, savedHost{Label: "Prod root", Address: "prod.example.com", User: "", Port: 22})
	if err := saveState(options.StatePath, savedState{Hosts: hosts}); err != nil {
		t.Fatal(err)
	}
	state := newTestState(t, options)
	state.Click(hitCommandPalette)
	app.TextEvent{Kind: app.TextInsert, Text: "ssh://prod.example.com:22"}.Apply(state.EditorFor(hitCommandPaletteSearch))
	state.refreshCommandPalette()
	palette := &state.commandPalette
	if len(palette.visible) != 1 || palette.entries[palette.visible[0]].target != hitConnectPickList.At(int(state.hosts[3].ID)) {
		t.Fatalf("the explicit-port URI matched %+v, want only the default account", palette.visible)
	}
	state.Key(gfx.KeyEvent{Target: hitCommandPaletteSearch, Key: gfx.KeyEnter})
	session, ok := state.sessionByIDPointer(state.activeSessionID)
	if len(world.configs) != 1 || !ok || session.HostID != state.hosts[3].ID {
		t.Fatalf("Enter dialed %+v for session %+v, want the default-account host", world.configs, session)
	}
}

// TestCommandPaletteListsEverySameEndpointHostInCatalogOrder covers the
// grouping's shape: many configurations of one destination each keep a row, in
// the catalog's order, while one pass over the catalog groups them.
func TestCommandPaletteListsEverySameEndpointHostInCatalogOrder(t *testing.T) {
	options := testOptions(t)
	hosts := append([]savedHost{}, sampleHosts...)
	for index := 0; index < 5; index++ {
		hosts = append(hosts, savedHost{Label: fmt.Sprintf("Prod alias %d", index), Address: "prod.example.com", User: "deploy", Port: 22})
	}
	if err := saveState(options.StatePath, savedState{Hosts: hosts}); err != nil {
		t.Fatal(err)
	}
	state := newTestState(t, options)
	state.Click(hitCommandPalette)
	app.TextEvent{Kind: app.TextInsert, Text: "ssh://deploy@prod.example.com"}.Apply(state.EditorFor(hitCommandPaletteSearch))
	state.refreshCommandPalette()
	palette := &state.commandPalette
	var got []string
	for _, index := range palette.visible {
		id, ok := palette.entries[index].target.In(hitConnectPickList)
		if !ok {
			t.Fatalf("row %d is not a host", index)
		}
		host, ok := state.hostByID(uint32(id))
		if !ok {
			t.Fatalf("row %d names no host", index)
		}
		got = append(got, host.Label)
	}
	want := []string{"Production", "Prod alias 0", "Prod alias 1", "Prod alias 2", "Prod alias 3", "Prod alias 4"}
	if len(got) != len(want) {
		t.Fatalf("rows = %v, want %v", got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("rows = %v, want the catalog order %v", got, want)
		}
	}
}

// TestCommandPaletteOffersANewHostForASavedAddressOnAnotherPort covers the
// port part of the destination rule: the same address on another port is a
// different destination, so it is neither suppressed nor searched away.
func TestCommandPaletteOffersANewHostForASavedAddressOnAnotherPort(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.Click(hitCommandPalette)
	app.TextEvent{Kind: app.TextInsert, Text: "prod.example.com:2222"}.Apply(state.EditorFor(hitCommandPaletteSearch))
	state.refreshCommandPalette()
	palette := &state.commandPalette
	if len(palette.visible) != 1 || palette.entries[palette.visible[0]].target != hitCommandPaletteNewHost {
		t.Fatalf("the unsaved port offered %+v", palette.visible)
	}
	state.Key(gfx.KeyEvent{Target: hitCommandPaletteSearch, Key: gfx.KeyEnter})
	if state.modal != modalNewHost || state.editor.port.String() != "2222" || state.editor.address.String() != "prod.example.com" {
		t.Fatalf("Enter modal=%d port=%q address=%q", state.modal, state.editor.port.String(), state.editor.address.String())
	}
}

// TestCommandPaletteOffersNothingForAnInvalidExplicitPort guards the edge of
// the form offer: an explicit port that names nothing is not a legal endpoint,
// so no row appears for it.
func TestCommandPaletteOffersNothingForAnInvalidExplicitPort(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.Click(hitCommandPalette)
	app.TextEvent{Kind: app.TextInsert, Text: "new.example.com:99999"}.Apply(state.EditorFor(hitCommandPaletteSearch))
	state.refreshCommandPalette()
	if len(state.commandPalette.visible) != 0 {
		t.Fatalf("an invalid port offered %+v", state.commandPalette.visible)
	}
}

// TestCommandPalettePrefillsALegalShortHostnameAndKeepsCommandEnters covers
// the single-label end of the endpoint rule: a legal short host name nothing
// else matched opens the prefilled form, while a command the palette already
// answers keeps its Enter.
// TestCommandPaletteFindsASavedVNCByItsBareEndpoint covers the port part of
// the target inference: a bare address on a VNC port names the VNC host, so it
// is found instead of offered again as a new host.
func TestCommandPaletteFindsASavedVNCByItsBareEndpoint(t *testing.T) {
	options := testOptions(t)
	hosts := append([]savedHost{}, sampleHosts...)
	hosts = append(hosts, savedHost{Label: "Display", Address: "display.example.com", User: "viewer", Port: 5900, savedTransport: savedTransport{Protocol: "vnc"}})
	if err := saveState(options.StatePath, savedState{Hosts: hosts}); err != nil {
		t.Fatal(err)
	}
	state := newTestState(t, options)
	state.Click(hitCommandPalette)
	app.TextEvent{Kind: app.TextInsert, Text: "viewer@display.example.com:5900"}.Apply(state.EditorFor(hitCommandPaletteSearch))
	state.refreshCommandPalette()
	palette := &state.commandPalette
	if len(palette.visible) != 1 || palette.entries[palette.visible[0]].target != hitConnectPickList.At(int(state.hosts[3].ID)) {
		t.Fatalf("the VNC endpoint matched %+v", palette.visible)
	}
}

// TestCommandPaletteFindsASavedTelnetWhateverAccountIsTyped covers the account
// part of the target inference: the form takes no account from a paste into a
// Telnet host, so the search does not either.
func TestCommandPaletteFindsASavedTelnetWhateverAccountIsTyped(t *testing.T) {
	options := testOptions(t)
	hosts := append([]savedHost{}, sampleHosts...)
	hosts = append(hosts, savedHost{Label: "Board", Address: "board.example.com", Port: 23, savedTransport: savedTransport{Protocol: "telnet"}})
	if err := saveState(options.StatePath, savedState{Hosts: hosts}); err != nil {
		t.Fatal(err)
	}
	state := newTestState(t, options)
	state.Click(hitCommandPalette)
	app.TextEvent{Kind: app.TextInsert, Text: "admin@board.example.com:23"}.Apply(state.EditorFor(hitCommandPaletteSearch))
	state.refreshCommandPalette()
	palette := &state.commandPalette
	if len(palette.visible) != 1 || palette.entries[palette.visible[0]].target != hitConnectPickList.At(int(state.hosts[3].ID)) {
		t.Fatalf("the Telnet endpoint matched %+v", palette.visible)
	}
}

// TestCommandPaletteDistinguishesTheSSHTransportATypedSchemeNames covers the
// transport part of the destination rule: mosh:// names the mosh host of an
// address, ssh:// the plain SSH one, and neither offers the other's form.
func TestCommandPaletteDistinguishesTheSSHTransportATypedSchemeNames(t *testing.T) {
	options := testOptions(t)
	hosts := append([]savedHost{}, sampleHosts...)
	hosts = append(hosts, savedHost{Label: "Prod mosh", Address: "prod.example.com", User: "deploy", Port: 22, savedTransport: savedTransport{Terminal: "mosh"}})
	if err := saveState(options.StatePath, savedState{Hosts: hosts}); err != nil {
		t.Fatal(err)
	}
	state := newTestState(t, options)
	state.Click(hitCommandPalette)
	app.TextEvent{Kind: app.TextInsert, Text: "mosh://deploy@prod.example.com"}.Apply(state.EditorFor(hitCommandPaletteSearch))
	state.refreshCommandPalette()
	palette := &state.commandPalette
	if len(palette.visible) != 1 || palette.entries[palette.visible[0]].target != hitConnectPickList.At(int(state.hosts[3].ID)) {
		t.Fatalf("the mosh scheme matched %+v, want only the mosh host", palette.visible)
	}
	palette.search = text.Editor{}
	app.TextEvent{Kind: app.TextInsert, Text: "ssh://deploy@prod.example.com"}.Apply(state.EditorFor(hitCommandPaletteSearch))
	state.refreshCommandPalette()
	if len(palette.visible) != 1 || palette.entries[palette.visible[0]].target != hitConnectPickList.At(int(state.hosts[0].ID)) {
		t.Fatalf("the ssh scheme matched %+v, want only the plain SSH host", palette.visible)
	}
}

func TestCommandPalettePrefillsALegalShortHostnameAndKeepsCommandEnters(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.Click(hitCommandPalette)
	app.TextEvent{Kind: app.TextInsert, Text: "settings"}.Apply(state.EditorFor(hitCommandPaletteSearch))
	result := state.Key(gfx.KeyEvent{Target: hitCommandPaletteSearch, Key: gfx.KeyEnter})
	if !result.Handled || state.modal != modalNone || state.activeSection != sectionSettings {
		t.Fatalf("command Enter result=%+v modal=%d section=%d", result, state.modal, state.activeSection)
	}
	state.Click(hitCommandPalette)
	app.TextEvent{Kind: app.TextInsert, Text: "newserver"}.Apply(state.EditorFor(hitCommandPaletteSearch))
	state.refreshCommandPalette()
	palette := &state.commandPalette
	if len(palette.visible) != 1 || palette.entries[palette.visible[0]].target != hitCommandPaletteNewHost {
		t.Fatalf("the short host name offered %+v", palette.visible)
	}
	result = state.Key(gfx.KeyEvent{Target: hitCommandPaletteSearch, Key: gfx.KeyEnter})
	if !result.Handled || state.modal != modalNewHost || state.hostDialogMode != hostDialogAdd {
		t.Fatalf("host Enter result=%+v modal=%d mode=%d", result, state.modal, state.hostDialogMode)
	}
	if got := state.editor.address.String(); got != "newserver" {
		t.Fatalf("form address = %q", got)
	}
	if got := state.editor.user.String(); got != "" {
		t.Fatalf("form user = %q", got)
	}
	if got := state.editor.port.String(); got != "22" {
		t.Fatalf("form port = %q", got)
	}
}

func paletteLists(state *State, label string) bool {
	for _, entry := range state.commandPalette.entries {
		if entry.label == label {
			return true
		}
	}
	return false
}

// commandPaletteRow is the row of the visible list that stands for target: the
// value palette.selected and the row hits use. It is not the entry's index,
// because entries a search hides (saved hosts on an empty query) still occupy
// the entry slice.
func commandPaletteRow(t testing.TB, state *State, target gfx.ID) int {
	t.Helper()
	for row, index := range state.commandPalette.visible {
		if state.commandPalette.entries[index].target == target {
			return row
		}
	}
	t.Fatalf("command palette target %d is not listed", target)
	return -1
}
