//go:build darwin && cgo && !vivahead

// Package configpicker selects local configuration files and folders for import.
// Viva's open panel does not expose NSOpenPanel.showsHiddenFiles.
package configpicker

/*
#cgo LDFLAGS: -framework AppKit
#include <stdlib.h>
#include <stdbool.h>
char *pshellPickConfig(const char *title, bool directory, bool multiple);
*/
import "C"

import (
	"encoding/json"
	"errors"
	"unsafe"

	"github.com/vivaui/viva/app"
)

func OpenFiles(options app.OpenFileOptions) ([]string, error) {
	if len(options.Filters) != 0 {
		return app.OpenFiles(options)
	}
	return pick(options.Title, false, options.AllowMultiple)
}

func OpenDirectory(options app.OpenDirectoryOptions) (string, error) {
	if options.InitialDirectory != "" {
		return app.OpenDirectory(options)
	}
	paths, err := pick(options.Title, true, false)
	if err != nil {
		return "", err
	}
	return paths[0], nil
}

func pick(title string, directory, multiple bool) ([]string, error) {
	name := C.CString(title)
	defer C.free(unsafe.Pointer(name))
	result := C.pshellPickConfig(name, C.bool(directory), C.bool(multiple))
	if result == nil {
		return nil, errors.New("cannot open configuration picker")
	}
	defer C.free(unsafe.Pointer(result))
	if *result == 0 {
		return nil, app.ErrCanceled
	}
	var paths []string
	if err := json.Unmarshal([]byte(C.GoString(result)), &paths); err != nil || len(paths) == 0 {
		return nil, errors.New("invalid configuration picker result")
	}
	return paths, nil
}
