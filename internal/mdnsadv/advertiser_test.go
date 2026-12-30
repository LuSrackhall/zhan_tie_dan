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

// serverCalls 记录 newServer 的每次调用（zone 与网卡）。
type serverCalls struct {
	mu      sync.Mutex
	zones   []mdns.Zone
	ifaces  []*net.Interface
	servers []*fakeServer
	err     error
}

func stubNewServer(t *testing.T, c *serverCalls) {
	t.Helper()
	old := newServer
	newServer = func(z mdns.Zone, iface *net.Interface) (server, error) {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.err != nil {
			return nil, c.err
		}
		fs := &fakeServer{}
		c.zones = append(c.zones, z)
		c.ifaces = append(c.ifaces, iface)
		c.servers = append(c.servers, fs)
		return fs, nil
	}
	t.Cleanup(func() { newServer = old })
}

func (c *serverCalls) snapshot() (zones []mdns.Zone, ifaces []*net.Interface, servers []*fakeServer) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]mdns.Zone(nil), c.zones...), append([]*net.Interface(nil), c.ifaces...), append([]*fakeServer(nil), c.servers...)
}

// fakeSender 记录通过组播发送的每个记录批次。
type fakeSender struct {
	mu      sync.Mutex
	batches [][]dns.RR
	closed  bool
}

func (f *fakeSender) Send(records []dns.RR) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	copied := make([]dns.RR, 0, len(records))
	for _, rr := range records {
		copied = append(copied, dns.Copy(rr))
	}
	f.batches = append(f.batches, copied)
	return nil
}

func (f *fakeSender) Close() error {
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
	return nil
}

func (f *fakeSender) snapshot() (batches [][]dns.RR, closed bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]dns.RR(nil), f.batches...), f.closed
}

// senderFactory 记录 newSender 的每次调用（网卡与对应假 sender）。
type senderFactory struct {
	mu      sync.Mutex
	ifaces  []*net.Interface
	senders []*fakeSender
	err     error
}

func stubNewSender(t *testing.T, f *senderFactory) {
	t.Helper()
	old := newSender
	newSender = func(iface *net.Interface) (sender, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.err != nil {
			return nil, f.err
		}
		s := &fakeSender{}
		f.ifaces = append(f.ifaces, iface)
		f.senders = append(f.senders, s)
		return s, nil
	}
	t.Cleanup(func() { newSender = old })
}

func (f *senderFactory) snapshot() (ifaces []*net.Interface, senders []*fakeSender) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*net.Interface(nil), f.ifaces...), append([]*fakeSender(nil), f.senders...)
}

func testIface(name string, index int) *net.Interface {
	return &net.Interface{Index: index, Name: name, Flags: net.FlagUp | net.FlagMulticast}
}

func fixedIface(iface *net.Interface) func(net.IP) (*net.Interface, error) {
	return func(net.IP) (*net.Interface, error) { return iface, nil }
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

// batchIPs 校验一个批次全是 A 记录且 TTL 相同，返回 IP 列表与 TTL。
func batchIPs(t *testing.T, batch []dns.RR) (ips []string, ttl uint32) {
	t.Helper()
	if len(batch) == 0 {
		t.Fatal("空记录批次")
	}
	ttl = batch[0].Header().Ttl
	for _, rec := range batch {
		a, ok := rec.(*dns.A)
		if !ok {
			t.Fatalf("非 A 记录：%T", rec)
		}
		if a.Hdr.Ttl != ttl {
			t.Fatalf("批次内 TTL 不一致：%d vs %d", a.Hdr.Ttl, ttl)
		}
		if a.Hdr.Name != "zhan-tie-dan.local." {
			t.Fatalf("记录名 = %q", a.Hdr.Name)
		}
		ips = append(ips, a.A.String())
	}
	return ips, ttl
}

func TestAdvertiserStartStopLifecycle(t *testing.T) {
	calls := &serverCalls{}
	stubNewServer(t, calls)
	senders := &senderFactory{}
	stubNewSender(t, senders)
	en0 := testIface("en0", 1)

	ips := []net.IP{net.ParseIP("192.168.1.5")}
	a := New("zhan-tie-dan.local", func() ([]net.IP, error) { return ips, nil })
	a.ifaceFor = fixedIface(en0)
	if a.Running() {
		t.Fatal("新构造的 Advertiser 不应在运行")
	}
	if err := a.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if !a.Running() {
		t.Fatal("Start 后 Running 应为 true")
	}
	zones, serverIfaces, servers := calls.snapshot()
	if len(zones) != 1 {
		t.Fatalf("newServer 调用次数 = %d, want 1", len(zones))
	}
	if serverIfaces[0] != en0 {
		t.Fatalf("newServer iface = %+v, want en0（首选 IP 所在网卡）", serverIfaces[0])
	}
	if got := aRecordIPs(t, zones[0]); len(got) != 1 || got[0] != "192.168.1.5" {
		t.Fatalf("A 记录 = %v, want [192.168.1.5]", got)
	}
	sendIfaces, fs := senders.snapshot()
	if len(fs) != 1 || sendIfaces[0] != en0 {
		t.Fatalf("newSender 调用 = %v, want 1 次且网卡 en0", sendIfaces)
	}
	// Start 时发送一次 announce（TTL=120）。
	batch, _ := fs[0].snapshot()
	if len(batch) != 1 {
		t.Fatalf("Start 后发送批次 = %d, want 1（announce）", len(batch))
	}
	if gotIPs, ttl := batchIPs(t, batch[0]); ttl != ttlAnnounce || len(gotIPs) != 1 || gotIPs[0] != "192.168.1.5" {
		t.Fatalf("announce = %v ttl=%d, want [192.168.1.5] ttl=%d", gotIPs, ttl, ttlAnnounce)
	}

	// IP 变化：先 goodbye 旧地址（TTL=0），再 announce 新地址（TTL=120）。
	ips = []net.IP{net.ParseIP("192.168.1.6")}
	a.refresh()
	if got := aRecordIPs(t, zones[0]); len(got) != 1 || got[0] != "192.168.1.6" {
		t.Fatalf("refresh 后 A 记录 = %v, want [192.168.1.6]", got)
	}
	batch, _ = fs[0].snapshot()
	if len(batch) != 3 {
		t.Fatalf("IP 变化后发送批次 = %d, want 3（announce + goodbye + announce）", len(batch))
	}
	if gotIPs, ttl := batchIPs(t, batch[1]); ttl != ttlGoodbye || len(gotIPs) != 1 || gotIPs[0] != "192.168.1.5" {
		t.Fatalf("goodbye = %v ttl=%d, want [192.168.1.5] ttl=0", gotIPs, ttl)
	}
	if gotIPs, ttl := batchIPs(t, batch[2]); ttl != ttlAnnounce || len(gotIPs) != 1 || gotIPs[0] != "192.168.1.6" {
		t.Fatalf("新 announce = %v ttl=%d, want [192.168.1.6] ttl=%d", gotIPs, ttl, ttlAnnounce)
	}

	a.Stop()
	if a.Running() {
		t.Fatal("Stop 后 Running 应为 false")
	}
	if !servers[0].wasShutdown() {
		t.Fatal("Stop 应关闭 mdns server")
	}
	batch, closed := fs[0].snapshot()
	if !closed {
		t.Fatal("Stop 应关闭 sender")
	}
	if gotIPs, ttl := batchIPs(t, batch[len(batch)-1]); ttl != ttlGoodbye || len(gotIPs) != 1 || gotIPs[0] != "192.168.1.6" {
		t.Fatalf("Stop goodbye = %v ttl=%d, want [192.168.1.6] ttl=0", gotIPs, ttl)
	}
	if err := a.Start(); err != nil {
		t.Fatalf("二次 Start: %v", err)
	}
	zones, serverIfaces, _ = calls.snapshot()
	sendIfaces, fs = senders.snapshot()
	if !a.Running() || len(zones) != 2 || len(fs) != 2 || serverIfaces[1] != en0 || sendIfaces[1] != en0 {
		t.Fatalf("二次 Start 后 running=%v zones=%d senders=%d", a.Running(), len(zones), len(fs))
	}
	a.Stop()
}

func TestAdvertiserStartErrorReturns(t *testing.T) {
	calls := &serverCalls{err: fmt.Errorf("bind udp 5353: address already in use")}
	stubNewServer(t, calls)
	senders := &senderFactory{}
	stubNewSender(t, senders)

	a := New("zhan-tie-dan.local", func() ([]net.IP, error) { return []net.IP{net.ParseIP("192.168.1.5")}, nil })
	a.ifaceFor = fixedIface(testIface("en0", 1))
	if err := a.Start(); err == nil {
		t.Fatal("newServer 失败时 Start 应返回错误")
	}
	if a.Running() {
		t.Fatal("Start 失败后不应在运行")
	}
	if _, fs := senders.snapshot(); len(fs) != 0 {
		t.Fatalf("newServer 失败时不应创建 sender，got %d", len(fs))
	}
}

func TestAdvertiserStartIfaceResolutionErrors(t *testing.T) {
	calls := &serverCalls{}
	stubNewServer(t, calls)
	senders := &senderFactory{}
	stubNewSender(t, senders)

	a := New("zhan-tie-dan.local", func() ([]net.IP, error) { return []net.IP{net.ParseIP("192.168.1.5")}, nil })
	a.ifaceFor = func(net.IP) (*net.Interface, error) { return nil, fmt.Errorf("no such interface") }
	if err := a.Start(); err == nil {
		t.Fatal("找不到首选 IP 所在网卡时 Start 应返回错误")
	}
	if a.Running() {
		t.Fatal("Start 失败后不应在运行")
	}
	if zones, _, _ := calls.snapshot(); len(zones) != 0 {
		t.Fatalf("网卡解析失败不应调用 newServer，got %d", len(zones))
	}

	// 网卡不支持组播同样拒绝启动。
	a.ifaceFor = fixedIface(&net.Interface{Index: 2, Name: "en2", Flags: net.FlagUp})
	if err := a.Start(); err == nil {
		t.Fatal("网卡不支持组播时 Start 应返回错误")
	}
}

func TestAdvertiserStartSenderErrorShutsDownServer(t *testing.T) {
	calls := &serverCalls{}
	stubNewServer(t, calls)
	senders := &senderFactory{err: fmt.Errorf("sender bind failed")}
	stubNewSender(t, senders)

	a := New("zhan-tie-dan.local", func() ([]net.IP, error) { return []net.IP{net.ParseIP("192.168.1.5")}, nil })
	a.ifaceFor = fixedIface(testIface("en0", 1))
	if err := a.Start(); err == nil {
		t.Fatal("newSender 失败时 Start 应返回错误")
	}
	if a.Running() {
		t.Fatal("Start 失败后不应在运行")
	}
	_, _, servers := calls.snapshot()
	if len(servers) != 1 || !servers[0].wasShutdown() {
		t.Fatal("newSender 失败应关闭已创建的 mdns server")
	}
}

func TestAdvertiserRefreshLoop(t *testing.T) {
	calls := &serverCalls{}
	stubNewServer(t, calls)
	senders := &senderFactory{}
	stubNewSender(t, senders)

	var mu sync.Mutex
	ips := []net.IP{net.ParseIP("192.168.1.5")}
	a := New("zhan-tie-dan.local", func() ([]net.IP, error) {
		mu.Lock()
		defer mu.Unlock()
		return ips, nil
	})
	a.ifaceFor = fixedIface(testIface("en0", 1))
	a.interval = 5 * time.Millisecond
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	defer a.Stop()

	zones, _, _ := calls.snapshot()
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

// TestAdvertiserRefreshIfaceChange 覆盖首选 IP 换到另一块网卡：旧网卡 goodbye、
// 关旧监听，新网卡重建监听与发送 socket 并 announce。
func TestAdvertiserRefreshIfaceChange(t *testing.T) {
	calls := &serverCalls{}
	stubNewServer(t, calls)
	senders := &senderFactory{}
	stubNewSender(t, senders)
	en0, en1 := testIface("en0", 1), testIface("en1", 2)

	ips := []net.IP{net.ParseIP("192.168.1.5")}
	a := New("zhan-tie-dan.local", func() ([]net.IP, error) { return ips, nil })
	a.ifaceFor = func(ip net.IP) (*net.Interface, error) {
		if ip.Equal(net.ParseIP("10.0.0.9")) {
			return en1, nil
		}
		return en0, nil
	}
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	ips = []net.IP{net.ParseIP("10.0.0.9")}
	a.refresh()

	zones, ifaces, servers := calls.snapshot()
	if len(zones) != 2 || ifaces[1] != en1 {
		t.Fatalf("换网卡后 newServer 调用 = %d 次，iface[1]=%+v，want en1", len(zones), ifaces[len(ifaces)-1])
	}
	if !servers[0].wasShutdown() {
		t.Fatal("换网卡应关闭旧网卡的 mdns server")
	}
	if got := aRecordIPs(t, zones[1]); len(got) != 1 || got[0] != "10.0.0.9" {
		t.Fatalf("新 zone A 记录 = %v, want [10.0.0.9]", got)
	}
	sendIfaces, fs := senders.snapshot()
	if len(fs) != 2 || sendIfaces[1] != en1 {
		t.Fatalf("换网卡后 sender 调用 = %d 次，iface[1]=%+v，want en1", len(fs), sendIfaces[len(sendIfaces)-1])
	}
	oldBatch, oldClosed := fs[0].snapshot()
	if !oldClosed {
		t.Fatal("换网卡应关闭旧 sender")
	}
	if gotIPs, ttl := batchIPs(t, oldBatch[len(oldBatch)-1]); ttl != ttlGoodbye || gotIPs[0] != "192.168.1.5" {
		t.Fatalf("旧网卡 goodbye = %v ttl=%d, want [192.168.1.5] ttl=0", gotIPs, ttl)
	}
	newBatch, _ := fs[1].snapshot()
	if len(newBatch) != 1 {
		t.Fatalf("新 sender 批次 = %d, want 1（announce）", len(newBatch))
	}
	if gotIPs, ttl := batchIPs(t, newBatch[0]); ttl != ttlAnnounce || gotIPs[0] != "10.0.0.9" {
		t.Fatalf("新网卡 announce = %v ttl=%d, want [10.0.0.9] ttl=%d", gotIPs, ttl, ttlAnnounce)
	}

	// Stop 用新网卡的 sender 发 goodbye。
	a.Stop()
	newBatch, newClosed := fs[1].snapshot()
	if !newClosed {
		t.Fatal("Stop 应关闭新 sender")
	}
	if gotIPs, ttl := batchIPs(t, newBatch[len(newBatch)-1]); ttl != ttlGoodbye || gotIPs[0] != "10.0.0.9" {
		t.Fatalf("Stop goodbye = %v ttl=%d, want [10.0.0.9] ttl=0", gotIPs, ttl)
	}
}

// TestAdvertiserRefreshRetriesWhenIfaceMissing 覆盖新首选 IP 找不到网卡：
// 本次不改动现有记录，下个周期重查成功后再切换。
func TestAdvertiserRefreshRetriesWhenIfaceMissing(t *testing.T) {
	calls := &serverCalls{}
	stubNewServer(t, calls)
	senders := &senderFactory{}
	stubNewSender(t, senders)
	en0, en1 := testIface("en0", 1), testIface("en1", 2)

	ips := []net.IP{net.ParseIP("192.168.1.5")}
	a := New("zhan-tie-dan.local", func() ([]net.IP, error) { return ips, nil })
	failNew := true
	a.ifaceFor = func(ip net.IP) (*net.Interface, error) {
		if ip.Equal(net.ParseIP("10.0.0.9")) {
			if failNew {
				return nil, fmt.Errorf("no such interface")
			}
			return en1, nil
		}
		return en0, nil
	}
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	zones, _, _ := calls.snapshot()
	ips = []net.IP{net.ParseIP("10.0.0.9")}
	a.refresh()
	if got := aRecordIPs(t, zones[0]); len(got) != 1 || got[0] != "192.168.1.5" {
		t.Fatalf("找不到网卡时不应改动现有记录：%v", got)
	}
	_, fs := senders.snapshot()
	if batch, _ := fs[0].snapshot(); len(batch) != 1 {
		t.Fatalf("找不到网卡时不应发送 goodbye/announce，批次 = %d", len(batch))
	}

	failNew = false
	a.refresh()
	zones, ifaces, _ := calls.snapshot()
	if len(zones) != 2 || ifaces[1] != en1 {
		t.Fatalf("重查成功后应在新网卡重建：zones=%d", len(zones))
	}
	if got := aRecordIPs(t, zones[1]); len(got) != 1 || got[0] != "10.0.0.9" {
		t.Fatalf("重查成功后记录 = %v, want [10.0.0.9]", got)
	}
	a.Stop()
}

func TestAdvertiserStopBeforeStartIsNoop(t *testing.T) {
	a := New("zhan-tie-dan.local", func() ([]net.IP, error) { return []net.IP{net.ParseIP("192.168.1.5")}, nil })
	a.Stop()
	if a.Running() {
		t.Fatal("未 Start 的 Stop 应为 no-op")
	}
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
