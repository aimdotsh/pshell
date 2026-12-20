package workbench

import (
	"sync"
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

type twoHopDesktopPicture struct {
	mu      sync.Mutex
	current chan struct{}
}

func (p *twoHopDesktopPicture) NextPictureChange() <-chan struct{} {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.current
}

func (p *twoHopDesktopPicture) emit() {
	p.mu.Lock()
	ch := p.current
	p.current = make(chan struct{})
	p.mu.Unlock()
	close(ch)
}

func TestNestedDesktopSettleWaitsForSecondHopFrame(t *testing.T) {
	source := &twoHopDesktopPicture{current: make(chan struct{})}
	frame := desktopFrameObservation{source: source, changed: source.NextPictureChange()}

	secondHopArrived := make(chan struct{})
	go func() {
		time.Sleep(15 * time.Millisecond)
		source.emit() // 第一跳：外层堡垒机指针/按下态微刷新
		time.Sleep(95 * time.Millisecond)
		close(secondHopArrived)
		source.emit() // 第二跳：内层 mstsc 目标窗口真实弹窗刷新（距离第一跳 > 45ms，但在 180ms 窗口内）
	}()

	if err := frame.settleWithQuiet(t.Context(), nestedDesktopSettleMS*time.Millisecond, nestedDesktopQuietWindow); err != nil {
		t.Fatal(err)
	}
	select {
	case <-secondHopArrived:
	default:
		t.Fatal("nested settle returned prematurely before the second-hop mstsc frame arrived")
	}
}
