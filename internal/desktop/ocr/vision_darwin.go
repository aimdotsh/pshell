//go:build darwin && cgo

package ocr

/*
#cgo LDFLAGS: -framework Foundation -framework CoreGraphics -framework Vision
#include <stdlib.h>
char *pshellRecognizeText(const void *pixels, int width, int height, char **error);
*/
import "C"

import (
	"encoding/json"
	"errors"
	"image"
	"math"
	"unsafe"
)

const Available = true

func recognize(width, height int, pixels []byte) ([]Text, error) {
	var message *C.char
	result := C.pshellRecognizeText(unsafe.Pointer(&pixels[0]), C.int(width), C.int(height), &message)
	if result == nil {
		if message == nil {
			return nil, errors.New("macOS Vision could not read the desktop frame")
		}
		defer C.free(unsafe.Pointer(message))
		return nil, errors.New(C.GoString(message))
	}
	defer C.free(unsafe.Pointer(result))
	var observations []struct {
		Text       string
		X, Y, W, H float64
		Confidence float64
	}
	if err := json.Unmarshal([]byte(C.GoString(result)), &observations); err != nil {
		return nil, err
	}
	frame := image.Rect(0, 0, width, height)
	text := make([]Text, 0, len(observations))
	for _, o := range observations {
		// Vision uses normalized coordinates with the origin at the lower left.
		bounds := image.Rect(
			int(math.Floor(o.X*float64(width))), int(math.Floor((1-o.Y-o.H)*float64(height))),
			int(math.Ceil((o.X+o.W)*float64(width))), int(math.Ceil((1-o.Y)*float64(height))),
		).Intersect(frame)
		if o.Text != "" && !bounds.Empty() {
			text = append(text, Text{Value: o.Text, Bounds: bounds, Confidence: o.Confidence})
		}
	}
	return text, nil
}

func closeEngine() {}
