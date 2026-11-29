// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

func (s *State) hasUnsavedNotes() bool {
	if len(s.notes.groupJobs) > 0 {
		return true
	}
	for id, d := range s.noteDrafts() {
		if s.noteIndex(id) >= 0 && d.changed() {
			return true
		}
	}
	if len(s.notes.list) == 0 && len(s.notes.folders) == 0 && len(s.lastSaved.Notes) == 0 && len(s.lastSaved.NoteFolders) == 0 {
		return false
	}
	if !s.hasSaved {
		return len(s.notes.list) > 0
	}
	return string(mustNoteJSON(s.notes.list)) != string(mustNoteJSON(s.lastSaved.Notes)) || string(mustNoteJSON(s.notes.folders)) != string(mustNoteJSON(s.lastSaved.NoteFolders))
}

func noteRevision(n savedNote) string {
	if n.Revision != "" {
		return n.Revision
	}
	return noteHash(n.Body)
}
func (s *State) noteConflict(n savedNote) savedNote {
	origin := n.ID
	n.ID = noteHash(origin + "\x00" + noteRevision(n))[:32]
	// A fork has its own lineage; old revisions belonged to the original note.
	n.Ancestors = nil
	n.Title += s.noteText(" (conflict ", "（冲突 ") + n.Updated + s.noteText(")", "）")
	return n
}
