//go:build !darwin || !cgo

package ocr

import "errors"

const Available = false

func recognize(int, int, []byte) ([]Text, error) {
	return nil, errors.New("local desktop OCR requires macOS with Vision support")
}
