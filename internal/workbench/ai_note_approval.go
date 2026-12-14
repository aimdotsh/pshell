// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"fmt"
	"strings"
	"unicode"

	"pshell/internal/ai/tools"
)

// Resolve the target from the window's library. Never use model-supplied
// text as the existing note's name or its linked file path.
func (s *State) noteChangePreview(a tools.NoteEditArgs) (string, string) {
	tr := s.noteText
	var summary strings.Builder
	var target string
	action := map[string]string{
		"create":        tr("Create note", "新建笔记"),
		"update":        tr("Update note", "更新笔记"),
		"replace":       tr("Replace text", "替换笔记内容"),
		"folder_create": tr("Create folder", "新建文件夹"),
		"folder_update": tr("Update folder", "修改文件夹"),
		"folder_delete": tr("Delete empty folder", "删除空文件夹"),
	}
	summary.WriteString(action[a.Action])
	if a.ID != "" {
		target = a.ID
		if strings.HasPrefix(a.Action, "folder_") {
			for _, f := range s.notes.folders {
				if f.ID == a.ID {
					target = fmt.Sprintf("%q (%s)", f.Name, a.ID)
					break
				}
			}
		} else if i := s.noteIndex(a.ID); i >= 0 {
			n := s.noteBrowserNote(s.notes.list[i])
			target = fmt.Sprintf("%q (%s)", noteSummary(n.Title, 96), a.ID)
			if n.Link != nil {
				target += fmt.Sprintf("\n%s %s", tr("Linked file", "关联文件"), aiLinkedPath(n.Link.Path))
			}
			if a.Body != nil {
				fmt.Fprintf(&summary, "\n- %q", noteSummary(n.Body, 160))
			}
		}
	}
	field := func(name string, value *string) {
		if value != nil {
			fmt.Fprintf(&summary, "\n%s %q", name, noteSummary(*value, 160))
		}
	}
	field(tr("Title", "标题"), a.Title)
	field(tr("Folder name", "文件夹名称"), a.Name)
	field(tr("Parent", "上级目录"), a.Parent)
	field(tr("Folder", "文件夹"), a.Folder)
	list := func(name string, values *[]string) {
		if values != nil {
			fmt.Fprintf(&summary, "\n%s %s", name, noteSummary(fmt.Sprintf("%q", *values), 128))
		}
	}
	list(tr("Tags", "标签"), a.Tags)
	list(tr("Hosts", "主机"), a.HostIDs)
	list(tr("Groups", "分组"), a.HostGroups)
	field("-", a.OldText)
	field("+", a.NewText)
	field("+", a.Body)
	return summary.String(), target
}

// Keep native path separators, but escape control characters in filenames
// so that a path cannot add lines to the confirmation.
func aiLinkedPath(path string) string {
	if strings.IndexFunc(path, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		return fmt.Sprintf("%q", path)
	}
	return path
}
