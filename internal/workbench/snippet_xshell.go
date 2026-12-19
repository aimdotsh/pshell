package workbench

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/ui"
	"pshell/internal/snippetimport"
)

var hitXshellImport = tree.ID(snippetsHits, "import-xshell")
var hitXshellClose = tree.ID(snippetsHits, "close-xshell")

func (s *State) xshellTitle() string {
	return s.noteText("Import Xshell commands", "导入 Xshell 快捷命令")
}

func (s *State) pickXshellCommands() {
	title := s.xshellTitle()
	paths, err := s.options.OpenFiles(app.OpenFileOptions{Title: title, Filters: []app.FileFilter{{Name: "Xshell", Pattern: "*.qblx;*.qbl"}}})
	if errors.Is(err, app.ErrCanceled) {
		return
	}
	if err != nil {
		s.showActionFailure(title, err, s.messages.ActionFeedback.FilePickerFailed)
		return
	}
	if len(paths) == 0 {
		return
	}
	parsed, err := readXshellCommands(paths[0])
	if err != nil {
		s.showActionFailure(title, err, s.messages.ActionFeedback.ReadFailed)
		return
	}
	s.previewXshellCommands(parsed)
}

func readXshellCommands(path string) (snippetimport.Result, error) {
	const limit = 16 << 20
	f, err := os.Open(path)
	if err != nil {
		return snippetimport.Result{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return snippetimport.Result{}, snippetimport.ErrUnrecognized
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit {
		return snippetimport.Result{}, snippetimport.ErrUnrecognized
	}
	return snippetimport.ParseXshell(data)
}

func (s *State) previewXshellCommands(parsed snippetimport.Result) {
	s.flushInlineSnippetSave()
	u := &s.snippets
	u.incoming = nil
	u.skipped = parsed.Skipped
	seen := map[string]bool{}
	for _, entry := range u.list {
		seen[entry.Command] = true
	}
	for _, item := range parsed.Entries {
		order := len(u.list) + len(u.incoming)
		cmd := strings.ReplaceAll(item.Command, "\r\n", "\n")
		if order >= maxSnippets || cmd == "" || cleanSnippetCommand(cmd, maxSnippetCommand) != cmd || seen[cmd] {
			u.skipped++
			continue
		}
		name := cleanSnippetText(item.Name, maxSnippetName)
		if name == "" {
			name = cleanSnippetText(cmd, maxSnippetName)
		}
		// Imports never inherit automatic Enter, scripts or shortcuts.
		entry := snippet{Name: name, Command: cmd, Group: cleanSnippetGroup(item.Group)}
		if name == "" || !snippetRecordFits(entry, order) {
			u.skipped++
			continue
		}
		seen[cmd] = true
		u.incoming = append(u.incoming, entry)
	}
	if len(u.incoming) == 0 {
		s.showActionWarning(s.xshellTitle(), s.noteText("No new commands to import.", "没有可导入的新命令。"))
		return
	}
	s.modal = modalXshellCommands
}

func (s *State) applyXshellCommands() {
	u := &s.snippets
	if s.modal != modalXshellCommands || len(u.incoming) == 0 || s.appAccessBlocked() {
		return
	}
	if u.inline.draft {
		s.stashInlineSnippetDraft()
		u.inline.draft = false
	}
	u.selected = len(u.list)
	u.list = append(u.list, u.incoming...)
	u.selectedFolder = u.list[u.selected].Group
	u.showSnippet(u.selected)
	s.snippetTreeExpandAncestors(u.selectedFolder)
	s.closeModal()
	s.refreshSnippets()
	s.save()
}

func (s *State) declareXshellCommands(c ui.C) {
	u := &s.snippets
	dlg := ui.Dialog(c, ui.DialogSpec{Title: s.xshellTitle(), Width: 560, Height: 360, Layer: dialogLayer, Scope: dialogScope, CloseID: hitXshellClose})
	dlg.Body(func() {
		ui.Column(c).Fill().Gap(8).Children(func() {
			ui.Text(c, fmt.Sprintf(s.noteText("%d new · %d skipped · Auto-run off", "新增 %d 条 · 跳过 %d 条 · 已关闭自动执行"), len(u.incoming), u.skipped))
			for _, entry := range u.incoming[:min(6, len(u.incoming))] {
				ui.Text(c, entry.Group+" / "+entry.Name+"   "+entry.Command).Ellipsis()
			}
			if len(u.incoming) > 6 {
				ui.Text(c, fmt.Sprintf(s.noteText("And %d more…", "另有 %d 条…"), len(u.incoming)-6))
			}
		})
	})
	dlg.Footer(func() {
		if dialogButton(c, s.messages.Cancel, components.ButtonSecondary, false).Clicked() {
			c.After(s.closeModal)
		}
		if dialogButton(c, s.xshellTitle(), components.ButtonDefault, false).Clicked() {
			c.After(s.applyXshellCommands)
		}
	})
}
