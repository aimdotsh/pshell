package rdp

import (
	"slices"
	"testing"
	"time"
)

func TestQueuedInputCoalescesMovesWithoutDisorderingClicksAndKeys(t *testing.T) {
	session := &Session{done: make(chan struct{})}
	blocked, release := make(chan struct{}), make(chan struct{})
	defer close(session.done)
	post := func(move bool, fn func()) {
		t.Helper()
		if err := session.ScheduleInput(move, fn); err != nil {
			t.Fatal(err)
		}
	}
	post(false, func() { close(blocked); <-release })
	<-blocked
	var sent []int
	for i, move := range []bool{true, true, false, true, true, false, false} {
		post(move, func() { sent = append(sent, i) })
	}
	finished := make(chan struct{})
	post(false, func() { close(finished) })
	close(release)
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("input did not drain after the transport resumed")
	}
	if want := []int{1, 2, 4, 5, 6}; !slices.Equal(sent, want) {
		t.Fatalf("sent %v, want %v", sent, want)
	}
}
