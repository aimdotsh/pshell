//go:build (!darwin || !cgo) && !windows

package ocr

import "errors"

const Available = false

func recognize(int, int, []byte) ([]Text, error) {
	return nil, errors.New("local desktop OCR requires macOS Vision or Windows Media OCR")
}

func closeEngine() {}
