// Adapted for pshell from Motty 92aaa46d5d under the Apache License, Version 2.0.
package rdp

import (
	"context"
	"errors"
	"net"
	"testing"
	"testing/synctest"

	"pshell/internal/desktop"
)

func TestOpenCancellation(t *testing.T) {
	const address = "rdp.test:3389"
	opts := desktop.Options{Password: "test", VerifyCertificate: func(string, []byte) error { return errors.New("unexpected certificate") }}
	t.Run("before dial", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		dial := func(context.Context, string, string) (net.Conn, error) {
			t.Error("dialed for a cancelled Open")
			return nil, context.Canceled
		}
		if _, err := Open(ctx, dial, address, opts); !errors.Is(err, context.Canceled) {
			t.Fatalf("Open: %v, want cancellation", err)
		}
	})
	t.Run("pending dial", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			started := make(chan struct{})
			dial := func(dialCtx context.Context, _, _ string) (net.Conn, error) {
				close(started)
				<-dialCtx.Done()
				return nil, dialCtx.Err()
			}
			result := make(chan error, 1)
			go func() {
				_, err := Open(ctx, dial, address, opts)
				result <- err
			}()
			select {
			case <-started:
			case err := <-result:
				t.Fatalf("Open returned before dial: %v", err)
			}
			cancel()
			synctest.Wait()
			select {
			case err := <-result:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("Open: %v, want cancellation", err)
				}
			default:
				t.Fatal("Open still waits for the dial timeout after cancellation")
			}
		})
	})
}
