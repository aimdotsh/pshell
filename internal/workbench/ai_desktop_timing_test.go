package workbench

import (
	"testing"
	"time"

	"pshell/internal/ai/tools"
)

type quietDesktopPicture struct{ changed chan struct{} }

func (picture quietDesktopPicture) NextPictureChange() <-chan struct{} { return picture.changed }

func TestDesktopScreenshotSettlesEarlyAfterAnObservedFrame(t *testing.T) {
	changed := make(chan struct{})
	close(changed)
	frame := desktopFrameObservation{source: quietDesktopPicture{changed: make(chan struct{})}, changed: changed}
	start := time.Now()
	if err := frame.settle(t.Context(), time.Second); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed >= 750*time.Millisecond {
		t.Fatalf("waited for the fallback despite a stable updated picture: %v", elapsed)
	}
}

func TestDesktopScreenshotKeepsAnExplicitSettleDelay(t *testing.T) {
	mouse, err := tools.DecodeDesktopMouse([]byte(`{"action":"click","x":100,"y":100,"settle_ms":350}`))
	if err != nil || mouse.AdaptiveSettle || mouse.SettleMS != 350 {
		t.Fatalf("mouse timing = %+v, %v", mouse, err)
	}
	keyboard, err := tools.DecodeDesktopKeyboard([]byte(`{"action":"key","key":"enter"}`))
	if err != nil || !keyboard.AdaptiveSettle || keyboard.SettleMS != tools.DefaultDesktopSettleMS {
		t.Fatalf("keyboard timing = %+v, %v", keyboard, err)
	}
}
