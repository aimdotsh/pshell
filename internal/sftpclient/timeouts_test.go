package sftpclient

import (
	"context"
	"errors"
	"io"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestOpenTimeoutPreservesSSH(t *testing.T) {
	for _, accept := range []bool{false, true} {
		var first atomic.Bool
		closed := make(chan struct{})
		client, _ := testSubsystemServer(t, false, func(ch ssh.Channel, req *ssh.Request) bool {
			if first.Swap(true) {
				return false
			}
			if accept {
				_ = req.Reply(true, nil)
			}
			_, _ = io.Copy(io.Discard, ch)
			close(closed)
			return true
		})
		ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
		_, err := OpenContext(ctx, client)
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) || IsSubsystemRefused(err) {
			t.Fatalf("accepted %v: %v", accept, err)
		}
		select {
		case <-closed:
		case <-time.After(time.Second):
			t.Fatal("timed-out file channel not closed")
		}
		r, err := Open(client)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = r.Getwd(); err != nil {
			t.Fatal(err)
		}
		_ = r.Close()
	}
}

type silentDirectory struct {
	*fakeRemote
	entered  chan struct{}
	received atomic.Uint64
}

func (r *silentDirectory) ReadDir(string) ([]os.FileInfo, error) {
	close(r.entered)
	<-r.closed
	return nil, os.ErrClosed
}
func (r *silentDirectory) receivedBytes() uint64 { return r.received.Load() }

func TestMetadataSilenceReopensOnlyOnRetry(t *testing.T) {
	for _, names := range []bool{false, true} {
		stalled := &silentDirectory{fakeRemote: &fakeRemote{closed: make(chan struct{})}, entered: make(chan struct{})}
		var opens atomic.Int32
		w := NewWorker(func() (Remote, error) {
			if opens.Add(1) == 1 {
				return stalled, nil
			}
			return &fakeRemote{closed: make(chan struct{}), cwd: "/new"}, nil
		}, nil)
		defer w.Close()
		w.silence = 80 * time.Millisecond
		if names {
			w.ListNames("/")
		} else {
			w.List("")
		}
		select {
		case <-stalled.entered:
		case <-time.After(time.Second):
			t.Fatal("not started")
		}
		stalled.received.Add(1)
		select {
		case <-w.Results():
			t.Fatal("active listing timed out")
		case <-time.After(100 * time.Millisecond):
		}
		if got := waitResult(t, w); !errors.Is(got.Err, ErrMetadataTimeout) || opens.Load() != 1 {
			t.Fatalf("unexpected timeout: %v", got.Err)
		}
		w.List("")
		if got := waitResult(t, w); got.Err != nil || got.Path != "/new" || opens.Load() != 2 {
			t.Fatalf("retry: %+v", got)
		}
	}
}

func TestCancelOpeningWorkerClosesLateChannel(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	late := &fakeRemote{closed: make(chan struct{})}
	w := NewWorker(func() (Remote, error) { close(entered); <-release; return late, nil }, nil)
	defer w.Close()
	w.List("/")
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("not opening")
	}
	w.Cancel()
	if got := waitResult(t, w); !errors.Is(got.Err, ErrCanceled) {
		t.Fatalf("cancel: %v", got.Err)
	}
	close(release)
	select {
	case <-late.closed:
	case <-time.After(time.Second):
		t.Fatal("abandoned channel retained")
	}
}
