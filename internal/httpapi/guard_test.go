package httpapi

import "testing"

func TestIsLoopbackRemote(t *testing.T) {
	cases := []struct {
		remote string
		want   bool
	}{
		{"", true},
		{"@", true},
		{"wails", true},
		{"127.0.0.1:5000", true},
		{"[::1]:8080", true},
		{"192.168.1.20:40000", false},
		{"203.0.113.9:80", false},
		// Wails 对进程内 webview 请求伪造 TEST-NET 地址；它只出现在进程内
		// 通道（由 DesktopAssetHandler 规范化），真实 TCP 客户端不可能是本机。
		{"192.0.2.1:1234", false},
		// 真实 TCP 来源总是数字 IP，主机名一律按非本机处理。
		{"localhost:6680", false},
	}
	for _, tc := range cases {
		if got := isLoopbackRemote(tc.remote); got != tc.want {
			t.Errorf("isLoopbackRemote(%q) = %v, want %v", tc.remote, got, tc.want)
		}
	}
}
