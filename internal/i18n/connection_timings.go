// Derived from Motty 0.5.18 internal/i18n/connection_timings.go (Apache-2.0).
// Modified for pshell with cancellation and user wait guidance.
package i18n

type ConnectionTimingsMessages struct {
	Title, IncludesPrompts, Preparation, Transport, KeyExchange, Authentication string
	Running, Completed, Failed, Canceled                                        string
}

func (language Language) ConnectionTimings() ConnectionTimingsMessages {
	switch language {
	case Chinese:
		return ConnectionTimingsMessages{"SSH 连接详情", "认证耗时包含等待用户输入的时间，密钥交换包含主机密钥确认时间。复用连接显示原始连接的耗时。", "准备", "传输（代理或跳板）", "密钥交换", "认证", "进行中", "完成", "失败", "已取消"}
	case TraditionalChinese:
		return ConnectionTimingsMessages{"SSH 連線詳情", "驗證耗時包含等待使用者輸入的時間，金鑰交換包含主機金鑰確認時間。共用連線顯示原始連線的耗時。", "準備", "傳輸（代理或跳板）", "金鑰交換", "驗證", "進行中", "完成", "失敗", "已取消"}
	default:
		return ConnectionTimingsMessages{"SSH connection details", "Authentication includes time waiting for input. Key exchange includes host key confirmation. Shared tabs show the original connection times.", "Preparation", "Transport (proxy or jump)", "Key exchange", "Authentication", "Running", "Completed", "Failed", "Canceled"}
	}
}
