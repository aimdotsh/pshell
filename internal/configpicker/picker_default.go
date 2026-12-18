//go:build !darwin || !cgo || vivahead

// Package configpicker selects local configuration files and folders for import.
package configpicker

import "github.com/vivaui/viva/app"

func OpenFiles(options app.OpenFileOptions) ([]string, error) {
	return app.OpenFiles(options)
}

func OpenDirectory(options app.OpenDirectoryOptions) (string, error) {
	return app.OpenDirectory(options)
}
