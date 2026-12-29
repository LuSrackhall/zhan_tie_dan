package mdnsadv

import (
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/mdns"
	"github.com/miekg/dns"
)

type fakeServer struct {
	mu       sync.Mutex
	shutdown bool
}

func (f *fakeServer) Shutdown() error {
	f.mu.Lock()
	f.shutdown = true
	f.mu.Unlock()
	return nil
}

func (f *fakeServer) wasShutdown() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.shutdown
}

func stubNewServer(t *testing.T, fs *fakeServer, zones *[]mdns.Zone) {
	t.Helper()
	old := newServer
	newServer = func(z mdns.Zone) (server, error) {
		*zones = append(*zones, z)
		return fs, nil
	}
	t.Cleanup(func() { newServer = old })
}

func aRecordIPs(t *testing.T, z mdns.Zone) []string {
	t.Helper()
	recs := z.Records(dns.Question{Name: "zhan-tie-dan.local.", Qtype: dns.TypeA, Qclass: dns.ClassINET})
	out := make([]string, 0, len(recs))
	for _, rec := range recs {
		a, ok := rec.(*dns.A)
		if !ok {
			t.Fatalf("非 A 记录：%T", rec)
		}
		out = append(out, a.A.String())
	}
	return out
}

func TestAdvertiserStartStopLifecycle(t *testing.T) {
	fs := &fakeServer{}
	var zones []mdns.Zone
	stubNewServer(t, fs, &zones)

	ips := []net.IP{net.ParseIP("192.168.1.5")}
	a := New("zhan-tie-dan.local", func() ([]net.IP, error) { return ips, nil })
	if a.Running() {
		t.Fatal("新构造的 Advertiser 不应在运行")
	}
	if err := a.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if !a.Running() {
		t.Fatal("Start 后 Running 应为 true")
	}
	if len(zones) != 1 {
		t.Fatalf("newServer 调用次数 = %d, want 1", len(zones))
	}
	if got := aRecordIPs(t, zones[0]); len(got) != 1 || got[0] != "192.168.1.5" {
		t.Fatalf("A 记录 = %v, want [192.168.1.5]", got)
	}

	ips = []net.IP{net.ParseIP("192.168.1.6")}
	a.refresh()
	if got := aRecordIPs(t, zones[0]); len(got) != 1 || got[0] != "192.168.1.6" {
		t.Fatalf("refresh 后 A 记录 = %v, want [192.168.1.6]", got)
	}

	a.Stop()
	if a.Running() {
		t.Fatal("Stop 后 Running 应为 false")
	}
	if !fs.wasShutdown() {
		t.Fatal("Stop 应关闭 mdns server")
	}
	if err := a.Start(); err != nil {
		t.Fatalf("二次 Start: %v", err)
	}
	if !a.Running() || len(zones) != 2 {
		t.Fatalf("二次 Start 后 running=%v zones=%d", a.Running(), len(zones))
	}
	a.Stop()
}

func TestAdvertiserStartErrorReturns(t *testing.T) {
	old := newServer
	newServer = func(mdns.Zone) (server, error) { return nil, fmt.Errorf("bind udp 5353: address already in use") }
	t.Cleanup(func() { newServer = old })

	a := New("zhan-tie-dan.local", func() ([]net.IP, error) { return []net.IP{net.ParseIP("192.168.1.5")}, nil })
	if err := a.Start(); err == nil {
		t.Fatal("newServer 失败时 Start 应返回错误")
	}
	if a.Running() {
		t.Fatal("Start 失败后不应在运行")
	}
}

func TestAdvertiserRefreshLoop(t *testing.T) {
	fs := &fakeServer{}
	var zones []mdns.Zone
	stubNewServer(t, fs, &zones)

	var mu sync.Mutex
	ips := []net.IP{net.ParseIP("192.168.1.5")}
	a := New("zhan-tie-dan.local", func() ([]net.IP, error) {
		mu.Lock()
		defer mu.Unlock()
		return ips, nil
	})
	a.interval = 5 * time.Millisecond
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	defer a.Stop()

	mu.Lock()
	ips = []net.IP{net.ParseIP("10.0.0.9")}
	mu.Unlock()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if got := aRecordIPs(t, zones[0]); len(got) == 1 && got[0] == "10.0.0.9" {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("刷新循环未更新 A 记录：%v", aRecordIPs(t, zones[0]))
}

func TestSameIPs(t *testing.T) {
	a := []net.IP{net.ParseIP("192.168.1.5"), net.ParseIP("10.0.0.2")}
	b := []net.IP{net.ParseIP("10.0.0.2"), net.ParseIP("192.168.1.5")}
	if !sameIPs(a, b) {
		t.Fatal("同集合不同顺序应视为相同")
	}
	if sameIPs(a, b[:1]) {
		t.Fatal("不同长度应不同")
	}
	if sameIPs(a, []net.IP{net.ParseIP("192.168.1.5"), net.ParseIP("10.0.0.3")}) {
		t.Fatal("不同地址应不同")
	}
}
