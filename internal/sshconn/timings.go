// Derived from Motty 0.5.18 internal/sshconn/timings.go (Apache-2.0).
// Modified for pshell: omit endpoints, seal late callbacks and distinguish cancellation.
package sshconn

import (
	"context"
	"net/http/httptrace"
	"sync"
	"time"
)

type ConnectStage uint8

const (
	ConnectDNS ConnectStage = iota
	ConnectTCP
	ConnectTransport
	ConnectPreparation
	ConnectKeyExchange
	ConnectAuthentication
)

type TimingState uint8

const (
	TimingRunning TimingState = iota
	TimingCompleted
	TimingFailed
	TimingCanceled
)

type ConnectTiming struct {
	Stage   ConnectStage
	Elapsed time.Duration
	State   TimingState
}

// The initial route is sequential. Only the last stage can be running.
type routeTimings struct {
	mu      sync.Mutex
	rows    []ConnectTiming
	started time.Time
	clock   func() time.Time
}

func (r *routeTimings) now() time.Time {
	if r.clock != nil {
		return r.clock()
	}
	return time.Now()
}

// ConnectionTimings returns a detached snapshot of the original dial, even for shared tabs.
func (conn *Conn) ConnectionTimings() []ConnectTiming {
	r := &conn.transport().timings
	r.mu.Lock()
	defer r.mu.Unlock()
	rows := append([]ConnectTiming(nil), r.rows...)
	if i := len(rows) - 1; i >= 0 && rows[i].State == TimingRunning {
		rows[i].Elapsed = r.now().Sub(r.started)
	}
	return rows
}

func (r *routeTimings) start(stage ConnectStage) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.started = r.now()
	r.rows = append(r.rows, ConnectTiming{Stage: stage})
}

func (r *routeTimings) finish(ctx context.Context, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.rows) == 0 {
		return
	}
	last := &r.rows[len(r.rows)-1]
	if last.State != TimingRunning {
		return
	}
	last.Elapsed = r.now().Sub(r.started)
	last.State = TimingCompleted
	if err != nil {
		last.State = TimingFailed
		if ctx.Err() != nil {
			last.State = TimingCanceled
		}
	}
}

// Preserve net.Dialer's resolver and Happy Eyeballs. Only the overall dial
// decides TCP success. Late callbacks must never touch the next SSH stage.
func (r *routeTimings) dialTrace(ctx context.Context) (context.Context, func(error)) {
	var mu sync.Mutex
	var dns, tcp, done bool
	trace := &httptrace.ClientTrace{
		DNSStart: func(httptrace.DNSStartInfo) {
			mu.Lock()
			defer mu.Unlock()
			if !done && !dns && !tcp {
				dns = true
				r.start(ConnectDNS)
			}
		},
		DNSDone: func(info httptrace.DNSDoneInfo) {
			mu.Lock()
			defer mu.Unlock()
			if !done && dns && !tcp {
				r.finish(ctx, info.Err)
			}
		},
		ConnectStart: func(string, string) {
			mu.Lock()
			defer mu.Unlock()
			if !done && !tcp {
				if dns {
					r.finish(ctx, nil)
				}
				tcp = true
				r.start(ConnectTCP)
			}
		},
	}
	return httptrace.WithClientTrace(ctx, trace), func(err error) {
		mu.Lock()
		defer mu.Unlock()
		if !done && (dns || tcp) {
			r.finish(ctx, err)
		}
		done = true
	}
}
