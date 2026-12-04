package netinfo

import (
	"errors"
	"net"
	"testing"
)

func TestPickPrefersPrivate(t *testing.T) {
	got, err := pick([]net.IP{
		net.ParseIP("100.64.3.4"),  // CGNAT，非私网
		net.ParseIP("192.168.1.5"), // 私网
	})
	if err != nil {
		t.Fatal(err)
	}
	if !got.Equal(net.ParseIP("192.168.1.5")) {
		t.Fatalf("pick = %v, want 192.168.1.5", got)
	}
}

func TestPickStableAmongSameClass(t *testing.T) {
	// 同档地址按字符串序决出唯一结果（保证稳定），与输入顺序无关。
	got, err := pick([]net.IP{
		net.ParseIP("192.168.1.5"),
		net.ParseIP("192.168.1.20"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !got.Equal(net.ParseIP("192.168.1.20")) {
		t.Fatalf("pick = %v, want 192.168.1.20", got)
	}
}

func TestPickFallsBackToNonPrivate(t *testing.T) {
	got, err := pick([]net.IP{net.ParseIP("100.64.3.4")})
	if err != nil {
		t.Fatal(err)
	}
	if !got.Equal(net.ParseIP("100.64.3.4")) {
		t.Fatalf("pick = %v, want 100.64.3.4", got)
	}
}

func TestPickEmpty(t *testing.T) {
	if _, err := pick(nil); !errors.Is(err, ErrNoLAN) {
		t.Fatalf("err = %v, want ErrNoLAN", err)
	}
}

func TestPickPrefersCommonLANOverVPN(t *testing.T) {
	// VPN 虚拟网卡常落在 10/8；常见局域网段 192.168/16 应优先。
	got, err := pick([]net.IP{
		net.ParseIP("10.8.0.2"),
		net.ParseIP("192.168.1.5"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !got.Equal(net.ParseIP("192.168.1.5")) {
		t.Fatalf("pick = %v, want 192.168.1.5", got)
	}
}

func TestRankOrderAndDedupe(t *testing.T) {
	got := rank([]net.IP{
		net.ParseIP("100.64.3.4"),  // 非私网，最后
		net.ParseIP("10.8.0.2"),    // 10/8
		net.ParseIP("192.168.1.5"), // 192.168/16
		net.ParseIP("192.168.1.5"), // 重复项
		net.ParseIP("172.20.1.2"),  // 172.16/12
	})
	want := []string{"192.168.1.5", "172.20.1.2", "10.8.0.2", "100.64.3.4"}
	if len(got) != len(want) {
		t.Fatalf("rank len = %d (%v), want %d", len(got), got, len(want))
	}
	for i, w := range want {
		if got[i].String() != w {
			t.Fatalf("rank[%d] = %v, want %s（完整结果 %v）", i, got[i], w, got)
		}
	}
}

func TestURLFor(t *testing.T) {
	if got, want := URLFor(net.ParseIP("192.168.1.5"), 6680), "http://192.168.1.5:6680/m"; got != want {
		t.Fatalf("URLFor = %q, want %q", got, want)
	}
	if got, want := URLFor(net.ParseIP("::1"), 6680), "http://[::1]:6680/m"; got != want {
		t.Fatalf("URLFor v6 = %q, want %q", got, want)
	}
}
