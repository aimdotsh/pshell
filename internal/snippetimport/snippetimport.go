// Package snippetimport decodes local Xshell quick-command sets.
package snippetimport

import "errors"

var ErrUnrecognized = errors.New("invalid Xshell quick command file")

type Entry struct {
	Name, Command, Group string
	Run                  bool
}
type Result struct {
	Entries []Entry
	Skipped int
}
