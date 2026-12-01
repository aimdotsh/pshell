package workbench

import (
	"slices"
	"strings"
)

func (s *State) noteMatchesSearch(note savedNote, query string) bool {
	return newNoteSearch(query, false).matches(s.noteBrowserNote(note))
}

// A note search matches any alternative whose terms all occur in the note.
// The note tool splits alternatives into keywords. The note editor uses phrases.
type noteSearch [][]string

func newNoteSearch(query string, splitWords bool) noteSearch {
	if query == "" {
		return nil
	}
	alternatives := strings.Split(strings.ToLower(query), "|")
	var search noteSearch
	for _, alternative := range alternatives {
		if len(alternatives) > 1 {
			alternative = strings.TrimSpace(alternative)
		}
		if splitWords {
			if words := strings.Fields(alternative); len(words) > 0 {
				search = append(search, words)
			}
		} else if alternative != "" {
			search = append(search, []string{alternative})
		}
	}
	return search
}

func (q noteSearch) matches(note savedNote) bool {
	if len(q) == 0 {
		return true
	}
	fields := []string{strings.ToLower(note.Title + "\n" + note.Body)}
	for _, tag := range note.Tags {
		if host, ok := parseNoteHost(tag); ok {
			fields = append(fields, strings.ToLower(host.Label), strings.ToLower(host.Address), strings.ToLower(host.User))
		} else if path, ok := parseNoteHostGroup(tag); ok {
			fields = append(fields, strings.ToLower(path))
		} else {
			fields = append(fields, strings.ToLower(tag))
		}
	}
	for _, terms := range q {
		if noteFieldsMatch(fields, terms) {
			return true
		}
	}
	return false
}

func noteFieldsMatch(fields, terms []string) bool {
	for _, term := range terms {
		if !slices.ContainsFunc(fields, func(field string) bool { return strings.Contains(field, term) }) {
			return false
		}
	}
	return true
}
