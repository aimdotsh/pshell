package sftpclient

import (
	"context"
	"errors"
	"io"
	"sync/atomic"
	"time"
)

const (
	subsystemTimeout = 25 * time.Second
	metadataTimeout  = 30 * time.Second
)

var ErrMetadataTimeout = errors.New("sftp: no response while reading directory metadata")

// Count inbound data only. A large directory can legitimately take longer
// than the silence budget, even before ReadDir returns its first entry.
type activityReader struct {
	io.Reader
	received atomic.Uint64
}

func (a *activityReader) Read(p []byte) (int, error) {
	n, err := a.Reader.Read(p)
	if n > 0 {
		a.received.Add(uint64(n))
	}
	return n, err
}
func (r remote) receivedBytes() uint64 {
	if r.activity == nil {
		return 0
	}
	return r.activity.received.Load()
}

func (w *Worker) generationDone(generation uint64) <-chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	if generation != w.generation {
		done := make(chan struct{})
		close(done)
		return done
	}
	return w.abandoned
}

// An opener can be waiting for an SSH channel without a session to close.
// Never install a late result into a new generation.
func (w *Worker) openBounded(generation uint64) (Remote, error) {
	abandoned := w.generationDone(generation)
	select {
	case <-abandoned:
		return nil, ErrCanceled
	default:
	}
	type result struct {
		client Remote
		err    error
	}
	ready := make(chan result)
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		client, err := w.open()
		select {
		case ready <- result{client, err}:
		case <-stop:
			if client != nil {
				_ = client.Close()
			}
		}
	}()
	timer := time.NewTimer(w.silence)
	defer timer.Stop()
	select {
	case r := <-ready:
		return r.client, r.err
	case <-abandoned:
		return nil, ErrCanceled
	case <-timer.C:
		return nil, context.DeadlineExceeded
	}
}

func (w *Worker) listBounded(client Remote, next request, generation uint64) (string, []Entry, error) {
	abandoned := w.generationDone(generation)
	type listing struct {
		path    string
		entries []Entry
		err     error
	}
	done := make(chan listing, 1)
	progress, _ := client.(interface{ receivedBytes() uint64 })
	var seen uint64
	if progress != nil {
		seen = progress.receivedBytes()
	}
	go func() {
		list := w.list
		if next.namesOnly {
			list = w.listNames
		}
		path, entries, err := list(client, next.remote, generation)
		done <- listing{path, entries, err}
	}()
	timer := time.NewTimer(w.silence)
	defer timer.Stop()
	for {
		select {
		case result := <-done:
			return result.path, result.entries, result.err
		case <-abandoned:
			return next.remote, nil, ErrCanceled
		case <-timer.C:
			if progress != nil {
				if now := progress.receivedBytes(); now != seen {
					seen = now
					timer.Reset(w.silence)
					continue
				}
			}
			return next.remote, nil, ErrMetadataTimeout
		}
	}
}
