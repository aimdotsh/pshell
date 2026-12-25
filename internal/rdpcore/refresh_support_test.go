// Adapted for pshell in 2026 under the Apache License, Version 2.0.

package rdp

import (
	"testing"
)

// 验证当服务端在 TS_GENERAL_CAPABILITYSET 中未声明支持 RefreshRect / SuppressOutput，或处于会话重激活期间时，
// 客户端不会违规发送对应 Share Data PDU 触发服务端断连。
func TestRefreshRectAndSuppressOutputRespectServerCapabilitiesAndReactivation(t *testing.T) {
	opts := DefaultOptions()
	opts.Host = "127.0.0.1"
	c, err := NewClient(opts)
	if err != nil {
		t.Fatal(err)
	}
	c.setState(StateConnected)
	c.framebuf = NewFramebuffer(64, 64)

	// 服务端未声明支持时，RefreshRect 与 SetOutputSuppressed 均应安全静默返回 nil 而非写底层连接（tpktConn 为 nil，若尝试写将触发异常或报错）。
	c.refreshRectUnsupported.Store(true)
	c.suppressOutputUnsupported.Store(true)
	if err := c.RefreshRect(0, 0, 10, 10); err != nil {
		t.Fatalf("RefreshRect when unsupported returned error: %v", err)
	}
	if err := c.SetOutputSuppressed(true); err != nil {
		t.Fatalf("SetOutputSuppressed(true) when unsupported returned error: %v", err)
	}
	if !c.outputSuppressed.Load() {
		t.Fatal("outputSuppressed flag should still track requested state")
	}

	// 重激活期间 RefreshRect 必须拒绝发送，SetOutputSuppressed 仅记录状态延后发送。
	c.refreshRectUnsupported.Store(false)
	c.suppressOutputUnsupported.Store(false)
	c.reactivating.Store(true)
	if err := c.RefreshRect(0, 0, 10, 10); err != ErrNotConnected {
		t.Fatalf("RefreshRect during reactivation = %v, want ErrNotConnected", err)
	}
	if err := c.SetOutputSuppressed(false); err != nil {
		t.Fatalf("SetOutputSuppressed(false) during reactivation = %v, want nil", err)
	}
	if c.outputSuppressed.Load() {
		t.Fatal("outputSuppressed should be updated to false during reactivation")
	}
}
