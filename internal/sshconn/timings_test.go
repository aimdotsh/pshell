// Modified for pshell from the design of Motty 0.5.18 internal/sshconn/timings.go (Apache-2.0).
package sshconn

import (
	"context"
	"errors"
	"net/http/httptrace"
	"slices"
	"testing"
	"time"
)

func assertRoute(t *testing.T, c *Conn, dials ...ConnectStage) {
	t.Helper()
	var want []ConnectStage
	for _, stage := range dials {
		want = append(want, stage, ConnectPreparation, ConnectKeyExchange, ConnectAuthentication)
	}
	rows := c.ConnectionTimings()
	if len(rows) != len(want) {
		t.Fatalf("route %+v, want %v", rows, want)
	}
	for i, row := range rows {
		if row.Stage != want[i] || row.State != TimingCompleted || row.Elapsed < 0 {
			t.Fatalf("stage %d: %+v, want %v", i, row, want[i])
		}
	}
}

func TestDialTimings(t *testing.T) {
	now := time.Unix(0, 0)
	c := new(Conn)
	c.timings.clock = func() time.Time { return now }
	ctx, finish := c.timings.dialTrace(context.Background())
	trace := httptrace.ContextClientTrace(ctx)
	trace.DNSStart(httptrace.DNSStartInfo{Host: "private.invalid"})
	now = now.Add(3 * time.Millisecond)
	trace.DNSDone(httptrace.DNSDoneInfo{})
	trace.ConnectStart("tcp", "private")
	now = now.Add(time.Millisecond)
	trace.ConnectStart("tcp", "fallback")
	now = now.Add(4 * time.Millisecond)
	finish(nil)
	c.timings.start(ConnectPreparation)
	trace.ConnectStart("tcp", "late")
	now = now.Add(2 * time.Millisecond)
	want := []ConnectTiming{{ConnectDNS, 3 * time.Millisecond, TimingCompleted}, {ConnectTCP, 5 * time.Millisecond, TimingCompleted}, {ConnectPreparation, 2 * time.Millisecond, TimingRunning}}
	rows := c.ConnectionTimings()
	if !slices.Equal(rows, want) {
		t.Fatalf("got %+v", rows)
	}
	rows[0].Elapsed = 0
	if !slices.Equal(c.ConnectionTimings(), want) {
		t.Fatal("snapshot aliases route")
	}
}

func TestFailedDNSTiming(t *testing.T) {
	c := new(Conn)
	ctx, finish := c.timings.dialTrace(context.Background())
	trace := httptrace.ContextClientTrace(ctx)
	trace.DNSStart(httptrace.DNSStartInfo{})
	err := errors.New("private resolver response")
	trace.DNSDone(httptrace.DNSDoneInfo{Err: err})
	finish(err)
	trace.ConnectStart("tcp", "late")
	rows := c.ConnectionTimings()
	if len(rows) != 1 || rows[0].Stage != ConnectDNS || rows[0].State != TimingFailed {
		t.Fatalf("got %+v", rows)
	}
}
