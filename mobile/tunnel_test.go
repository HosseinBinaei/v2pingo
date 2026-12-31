package mobile

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"testing"

	"github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/option"
	tun "github.com/sagernet/sing-tun"
	"github.com/sagernet/sing/common/control"

	"v2pingo/pkg/parser"
)

type fakePlatform struct {
	openTunFn      func(optionsJSON string) (int32, error)
	protectFn      func(fd int32) error
	interfacesJSON string
	lastOpenTun    string
}

func (f *fakePlatform) OpenTun(optionsJSON string) (int32, error) {
	f.lastOpenTun = optionsJSON
	if f.openTunFn != nil {
		return f.openTunFn(optionsJSON)
	}
	return 0, errors.New("not implemented")
}

func (f *fakePlatform) Protect(fd int32) error {
	if f.protectFn != nil {
		return f.protectFn(fd)
	}
	return nil
}

func (f *fakePlatform) StartDefaultInterfaceMonitor(listener InterfaceUpdateListener) error {
	return nil
}

func (f *fakePlatform) CloseDefaultInterfaceMonitor(listener InterfaceUpdateListener) error {
	return nil
}

func (f *fakePlatform) GetInterfaces() (string, error) {
	return f.interfacesJSON, nil
}

func TestPickBootstrapDNS(t *testing.T) {
	cases := []struct {
		name       string
		candidates []string
		want       string
	}{
		{"prefers ipv4", []string{"::1", "2001:db8::1", "10.0.0.1", "8.8.8.8"}, "10.0.0.1"},
		{"falls back to ipv6", []string{"2001:db8::1"}, "2001:db8::1"},
		{"skips loopback and junk", []string{"127.0.0.1", "::1", "not-an-ip"}, "1.1.1.1"},
		{"empty", nil, "1.1.1.1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := pickBootstrapDNS(tc.candidates); got != tc.want {
				t.Errorf("pickBootstrapDNS(%v) = %q, want %q", tc.candidates, got, tc.want)
			}
		})
	}
}

func TestNewTunnelValidation(t *testing.T) {
	platform := &fakePlatform{}
	if _, err := NewTunnel(`{}`, platform); err == nil {
		t.Fatal("expected an error for a missing rawLink")
	}
	if _, err := NewTunnel(`{`, platform); err == nil {
		t.Fatal("expected an error for invalid JSON")
	}
	if _, err := NewTunnel(`{"rawLink":"http://not-a-proxy"}`, platform); err == nil {
		t.Fatal("expected an error for an unsupported link")
	}
	if _, err := NewTunnel(`{"rawLink":"vless://11111111-2222-3333-4444-555555555555@example.com:443?security=tls"}`, nil); err == nil {
		t.Fatal("expected an error for a nil platform")
	}
	tunnel, err := NewTunnel(`{"rawLink":"vless://11111111-2222-3333-4444-555555555555@example.com:443?security=tls#n","bootstrapDns":["10.0.0.1"]}`, platform)
	if err != nil {
		t.Fatalf("NewTunnel error: %v", err)
	}
	if tunnel.bootstrapDNS != "10.0.0.1" {
		t.Errorf("bootstrapDNS = %q, want 10.0.0.1", tunnel.bootstrapDNS)
	}
	if tunnel.node == nil || tunnel.node.Protocol != "vless" || tunnel.node.Host != "example.com" {
		t.Errorf("unexpected parsed node: %+v", tunnel.node)
	}
	if tunnel.Running() {
		t.Error("a fresh tunnel must not be running")
	}
	if err := tunnel.Stop(); err != nil {
		t.Errorf("Stop on an idle tunnel must be a no-op, got %v", err)
	}
}

func TestBuildTunnelOptions(t *testing.T) {
	platform := newTunnelPlatform(&fakePlatform{})
	ctx := newTunnelContext(context.Background(), platform)

	t.Run("vless node", func(t *testing.T) {
		node, err := parser.ParseAndConvert("vless://11111111-2222-3333-4444-555555555555@example.com:443?security=tls&sni=example.com#n", 1)
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		options, err := buildTunnelOptions(ctx, node, "10.0.0.1")
		if err != nil {
			t.Fatalf("buildTunnelOptions: %v", err)
		}
		if len(options.Inbounds) != 1 || options.Inbounds[0].Type != "tun" {
			t.Fatalf("expected one tun inbound, got %+v", options.Inbounds)
		}
		// The app excludes itself from the VPN, so a kernel-listener stack
		// (system/mixed) cannot route its replies back through the TUN; only
		// the pure-userspace gVisor stack carries traffic reliably.
		tunInbound, ok := options.Inbounds[0].Options.(*option.TunInboundOptions)
		if !ok || tunInbound.Stack != "gvisor" {
			t.Fatalf("tunnel must use the gvisor stack, got %#v", options.Inbounds[0].Options)
		}
		if options.Route == nil || options.Route.Final != "proxy" || !options.Route.AutoDetectInterface {
			t.Fatalf("unexpected route options: %+v", options.Route)
		}
		if options.Route.DefaultDomainResolver == nil || options.Route.DefaultDomainResolver.Server != "dns-bootstrap" {
			t.Fatalf("unexpected default_domain_resolver: %+v", options.Route.DefaultDomainResolver)
		}
		if len(options.Outbounds) != 2 || options.Outbounds[0].Type != "vless" || options.Outbounds[0].Tag != "proxy" || options.Outbounds[1].Type != "direct" {
			t.Fatalf("unexpected outbounds: %+v", options.Outbounds)
		}
		// The bootstrap DNS server detours to the direct outbound; sing-box
		// rejects that unless the direct outbound is non-empty.
		directOptions, ok := options.Outbounds[1].Options.(*option.DirectOutboundOptions)
		if !ok || !directOptions.DisableTCPKeepAlive {
			t.Fatalf("direct outbound must be non-empty to serve as a DNS detour: %#v", options.Outbounds[1].Options)
		}
		if len(options.Endpoints) != 0 {
			t.Fatalf("unexpected endpoints: %+v", options.Endpoints)
		}
		if options.DNS == nil || len(options.DNS.Servers) != 2 || options.DNS.Final != "dns-remote" {
			t.Fatalf("unexpected DNS options: %+v", options.DNS)
		}
		if len(options.Route.Rules) != 3 {
			t.Fatalf("expected sniff, hijack-dns and private-direct rules, got %d", len(options.Route.Rules))
		}
		// clash_api makes box.New attach the traffic manager whose totals the
		// app shows as upload/download; the stub server fills its slot.
		if options.Experimental == nil || options.Experimental.ClashAPI == nil {
			t.Fatalf("tunnel options must enable experimental.clash_api for the traffic manager")
		}
	})

	t.Run("wireguard endpoint", func(t *testing.T) {
		node, err := parser.ParseAndConvert("wireguard://cHJpdmF0ZS1rZXktcHJpdmF0ZS1rZXktcHJpdmF0ZS0y@1.2.3.4:2408?publickey=cHVibGljLWtleS1wdWJsaWMta2V5LXB1YmxpYy1rZXky&address=172.16.0.2#wg", 1)
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		options, err := buildTunnelOptions(ctx, node, "10.0.0.1")
		if err != nil {
			t.Fatalf("buildTunnelOptions: %v", err)
		}
		if len(options.Endpoints) != 1 || options.Endpoints[0].Type != "wireguard" || options.Endpoints[0].Tag != "proxy" {
			t.Fatalf("expected the wireguard endpoint tagged proxy, got %+v", options.Endpoints)
		}
		if len(options.Outbounds) != 1 || options.Outbounds[0].Type != "direct" {
			t.Fatalf("unexpected outbounds for an endpoint node: %+v", options.Outbounds)
		}
	})
}

// Start must get past box creation and the DNS transports and reach the
// platform's OpenTun; the earlier "detour to an empty direct outbound" failure
// happened right before that point and is covered by the direct outbound
// options asserted in TestBuildTunnelOptions.
func TestTunnelStartReachesPlatformOpenTun(t *testing.T) {
	fake := &fakePlatform{openTunFn: func(optionsJSON string) (int32, error) {
		return 0, errors.New("platform-open-tun-called")
	}}
	tunnel, err := NewTunnel(`{"rawLink":"vless://11111111-2222-3333-4444-555555555555@example.com:443?security=tls#n","bootstrapDns":["10.0.0.1"]}`, fake)
	if err != nil {
		t.Fatalf("NewTunnel error: %v", err)
	}
	err = tunnel.Start()
	if err == nil {
		t.Fatal("expected Start to fail without a real TUN")
	}
	if !strings.Contains(err.Error(), "platform-open-tun-called") {
		t.Fatalf("Start must reach OpenTun without earlier config errors, got: %v", err)
	}
	if tunnel.Running() {
		t.Error("a failed Start must not leave the tunnel running")
	}
	if err := tunnel.Stop(); err != nil {
		t.Errorf("Stop after a failed Start must be a no-op, got %v", err)
	}
}

func TestTunnelPlatformOpenInterfacePassesOptions(t *testing.T) {
	fake := &fakePlatform{openTunFn: func(optionsJSON string) (int32, error) {
		return 0, errors.New("establish failed")
	}}
	platform := newTunnelPlatform(fake)
	options := &tun.Options{
		MTU:          9000,
		Inet4Address: []netip.Prefix{netip.MustParsePrefix("172.19.0.1/30")},
		Inet6Address: []netip.Prefix{netip.MustParsePrefix("fdfe:dcba:9876::1/126")},
		AutoRoute:    true,
		DNSMode:      "hijack",
	}
	_, err := platform.OpenInterface(options, option.TunPlatformOptions{})
	if err == nil || !strings.Contains(err.Error(), "establish failed") {
		t.Fatalf("expected the platform error to surface, got %v", err)
	}
	var payload tunnelTunOptions
	if err := json.Unmarshal([]byte(fake.lastOpenTun), &payload); err != nil {
		t.Fatalf("invalid openTun payload %q: %v", fake.lastOpenTun, err)
	}
	if payload.MTU != 9000 {
		t.Errorf("mtu = %d, want 9000", payload.MTU)
	}
	if len(payload.Addresses) != 2 || payload.Addresses[0] != "172.19.0.1/30" || payload.Addresses[1] != "fdfe:dcba:9876::1/126" {
		t.Errorf("addresses = %v", payload.Addresses)
	}
	hasV4, hasV6 := false, false
	for _, route := range payload.Routes {
		if route == "0.0.0.0/0" {
			hasV4 = true
		}
		if route == "::/0" {
			hasV6 = true
		}
	}
	if !hasV4 || !hasV6 {
		t.Errorf("routes = %v, want default IPv4 and IPv6 routes", payload.Routes)
	}
	if len(payload.DNSServers) != 2 || payload.DNSServers[0] != "172.19.0.2" || payload.DNSServers[1] != "fdfe:dcba:9876::2" {
		t.Errorf("dnsServers = %v, want the derived hijack addresses", payload.DNSServers)
	}
}

func TestTunnelPlatformNetworkInterfaces(t *testing.T) {
	fake := &fakePlatform{interfacesJSON: `[
		{"name":"wlan0","index":5,"mtu":1500,"addresses":["192.168.1.20/24","fe80::1/64"],"flags":17,"type":0,"dns":["192.168.1.1"],"gateway":["192.168.1.1"],"metered":false},
		{"name":"rmnet_data0","index":7,"mtu":1500,"addresses":["10.1.2.3/30"],"flags":17,"type":1,"dns":[],"gateway":[],"metered":true}
	]`}
	platform := newTunnelPlatform(fake)
	items, err := platform.NetworkInterfaces()
	if err != nil {
		t.Fatalf("NetworkInterfaces error: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("got %d interfaces, want 2", len(items))
	}
	wifi := items[0]
	if wifi.Name != "wlan0" || wifi.Index != 5 || wifi.MTU != 1500 || wifi.Type != 0 {
		t.Errorf("unexpected wifi interface: %+v", wifi)
	}
	if len(wifi.Addresses) != 2 || wifi.Addresses[0].String() != "192.168.1.20/24" {
		t.Errorf("unexpected wifi addresses: %v", wifi.Addresses)
	}
	if len(wifi.DNSServers) != 1 || wifi.DNSServers[0] != "192.168.1.1" {
		t.Errorf("unexpected wifi DNS: %v", wifi.DNSServers)
	}
	if len(wifi.Gateways) != 1 || wifi.Gateways[0].String() != "192.168.1.1" {
		t.Errorf("unexpected wifi gateways: %v", wifi.Gateways)
	}
	if items[1].Type != 1 || !items[1].Expensive {
		t.Errorf("unexpected cellular interface: %+v", items[1])
	}
}

func TestTunnelMonitorReportsNoNetwork(t *testing.T) {
	platform := newTunnelPlatform(&fakePlatform{})
	monitor := &tunnelMonitor{platform: platform}
	called := 0
	monitor.RegisterCallback(func(defaultInterface *control.Interface, flags int) {
		called++
		if defaultInterface != nil {
			t.Errorf("expected a nil interface when no network is available, got %+v", defaultInterface)
		}
	})
	monitor.UpdateDefaultInterface("", -1, false, false)
	if called != 1 {
		t.Fatalf("callback called %d times, want 1", called)
	}
	if monitor.DefaultInterface() != nil {
		t.Errorf("default interface must be nil, got %+v", monitor.DefaultInterface())
	}
}

func TestTunnelPlatformProtect(t *testing.T) {
	var protected int32
	platform := newTunnelPlatform(&fakePlatform{protectFn: func(fd int32) error {
		protected = fd
		return nil
	}})
	if err := platform.AutoDetectInterfaceControl(42); err != nil {
		t.Fatalf("AutoDetectInterfaceControl error: %v", err)
	}
	if protected != 42 {
		t.Errorf("Protected fd = %d, want 42", protected)
	}
}

func TestTunnelCountersWhenNotRunning(t *testing.T) {
	tunnel := &Tunnel{}
	var traffic struct {
		Upload      int64 `json:"upload"`
		Download    int64 `json:"download"`
		Connections int   `json:"connections"`
		Running     bool  `json:"running"`
	}
	if err := json.Unmarshal([]byte(tunnel.Traffic()), &traffic); err != nil {
		t.Fatalf("invalid Traffic JSON: %v", err)
	}
	if traffic.Running || traffic.Upload != 0 || traffic.Download != 0 || traffic.Connections != 0 {
		t.Errorf("idle tunnel must report zero traffic, got %+v", traffic)
	}
	if raw := tunnel.CheckExit(); !strings.Contains(raw, `"error"`) {
		t.Errorf("CheckExit on an idle tunnel must return an error JSON, got %q", raw)
	}
}

// startTestSOCKS5 runs a minimal no-auth SOCKS5 CONNECT proxy on localhost so
// the tunnel outbound stack can be exercised without a real VPN server.
func startTestSOCKS5(t *testing.T) (string, func()) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen socks5: %v", err)
	}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go serveTestSOCKS5(conn)
		}
	}()
	return listener.Addr().String(), func() { _ = listener.Close() }
}

func serveTestSOCKS5(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	greeting := make([]byte, 2)
	if _, err := io.ReadFull(reader, greeting); err != nil || greeting[0] != 5 {
		return
	}
	methods := make([]byte, int(greeting[1]))
	if _, err := io.ReadFull(reader, methods); err != nil {
		return
	}
	if _, err := conn.Write([]byte{5, 0}); err != nil {
		return
	}
	request := make([]byte, 4)
	if _, err := io.ReadFull(reader, request); err != nil || request[0] != 5 || request[1] != 1 {
		return
	}
	var host string
	switch request[3] {
	case 1:
		raw := make([]byte, 4)
		if _, err := io.ReadFull(reader, raw); err != nil {
			return
		}
		host = net.IP(raw).String()
	case 3:
		length := make([]byte, 1)
		if _, err := io.ReadFull(reader, length); err != nil {
			return
		}
		raw := make([]byte, int(length[0]))
		if _, err := io.ReadFull(reader, raw); err != nil {
			return
		}
		host = string(raw)
	case 4:
		raw := make([]byte, 16)
		if _, err := io.ReadFull(reader, raw); err != nil {
			return
		}
		host = net.IP(raw).String()
	default:
		return
	}
	portBytes := make([]byte, 2)
	if _, err := io.ReadFull(reader, portBytes); err != nil {
		return
	}
	port := int(portBytes[0])<<8 | int(portBytes[1])
	target, err := net.Dial("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		_, _ = conn.Write([]byte{5, 1, 0, 1, 0, 0, 0, 0, 0, 0})
		return
	}
	defer target.Close()
	if _, err := conn.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0}); err != nil {
		return
	}
	go func() {
		_, _ = io.Copy(target, reader)
		if tcp, ok := target.(*net.TCPConn); ok {
			_ = tcp.CloseWrite()
		}
	}()
	_, _ = io.Copy(conn, target)
}

// TestTunnelTrafficManagerAndExitCheck builds a tunnel box without the TUN
// inbound (the local test has no TUN device), against a local SOCKS5 proxy and
// a local HTTP probe endpoint. It verifies that experimental.clash_api +
// the stub server hand the traffic manager to the tunnel and that CheckExit
// dials through the proxy outbound and parses the exit IP.
func TestTunnelTrafficManagerAndExitCheck(t *testing.T) {
	socksAddr, stopSocks := startTestSOCKS5(t)
	defer stopSocks()

	probe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "203.0.113.7\n")
	}))
	defer probe.Close()
	originalProbes := exitProbeURLs
	exitProbeURLs = []string{probe.URL}
	defer func() { exitProbeURLs = originalProbes }()

	node, err := parser.ParseAndConvert("socks5://"+socksAddr+"#local", 1)
	if err != nil {
		t.Fatalf("parse socks node: %v", err)
	}
	fake := &fakePlatform{interfacesJSON: `[
		{"name":"lo","index":1,"mtu":65536,"addresses":["127.0.0.1/8"],"flags":21,"type":3,"dns":[],"gateway":[],"metered":false}
	]`}
	registerClashStub()
	holder := &trafficHolder{}
	platform := newTunnelPlatform(fake)
	ctx := newTunnelContext(context.WithValue(context.Background(), trafficHolderKey{}, holder), platform)
	options, err := buildTunnelOptions(ctx, node, "10.0.0.1")
	if err != nil {
		t.Fatalf("buildTunnelOptions: %v", err)
	}
	if len(options.Inbounds) != 1 || options.Inbounds[0].Type != "tun" {
		t.Fatalf("expected a tun inbound before stripping, got %+v", options.Inbounds)
	}
	options.Inbounds = nil
	instance, err := box.New(box.Options{Context: ctx, Options: *options})
	if err != nil {
		t.Fatalf("box.New: %v", err)
	}
	// The real TUN stack starts the interface monitor and gets a default
	// interface report from the platform; without the stack the test reports
	// it directly so the dialer can select the loopback interface.
	monitor, ok := platform.networkManager.InterfaceMonitor().(*tunnelMonitor)
	if !ok {
		t.Fatal("box did not create the platform tunnel monitor")
	}
	monitor.UpdateDefaultInterface("lo", 1, false, false)
	if err := instance.Start(); err != nil {
		_ = instance.Close()
		t.Fatalf("box start: %v", err)
	}
	if holder.manager == nil {
		_ = instance.Close()
		t.Fatal("the clash stub did not capture the traffic manager")
	}
	tunnel := &Tunnel{box: instance, traffic: holder.manager, running: true}
	defer func() {
		tunnel.running = false
		_ = instance.Close()
	}()

	var traffic struct {
		Running bool `json:"running"`
	}
	if err := json.Unmarshal([]byte(tunnel.Traffic()), &traffic); err != nil || !traffic.Running {
		t.Fatalf("expected a running traffic snapshot, got %q (err %v)", tunnel.Traffic(), err)
	}

	var exit struct {
		IP        string `json:"ip"`
		LatencyMs int64  `json:"latencyMs"`
		Error     string `json:"error"`
	}
	raw := tunnel.CheckExit()
	if err := json.Unmarshal([]byte(raw), &exit); err != nil {
		t.Fatalf("invalid CheckExit JSON %q: %v", raw, err)
	}
	if exit.Error != "" || exit.IP != "203.0.113.7" {
		t.Fatalf("CheckExit must return the probe's IP through the proxy, got %s", raw)
	}
}
