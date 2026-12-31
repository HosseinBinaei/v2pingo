package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/certificate"
	"github.com/sagernet/sing-box/adapter/endpoint"
	"github.com/sagernet/sing-box/adapter/inbound"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/adapter/service"
	"github.com/sagernet/sing-box/common/trafficcontrol"
	"github.com/sagernet/sing-box/dns"
	"github.com/sagernet/sing-box/dns/transport"
	"github.com/sagernet/sing-box/dns/transport/hosts"
	"github.com/sagernet/sing-box/dns/transport/local"
	"github.com/sagernet/sing-box/experimental"
	sblog "github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing-box/protocol/direct"
	"github.com/sagernet/sing-box/protocol/hysteria2"
	"github.com/sagernet/sing-box/protocol/shadowsocks"
	"github.com/sagernet/sing-box/protocol/socks"
	"github.com/sagernet/sing-box/protocol/trojan"
	"github.com/sagernet/sing-box/protocol/tun"
	"github.com/sagernet/sing-box/protocol/vless"
	"github.com/sagernet/sing-box/protocol/vmess"
	"github.com/sagernet/sing-box/protocol/wireguard"
	singjson "github.com/sagernet/sing/common/json"
	M "github.com/sagernet/sing/common/metadata"
	"github.com/sagernet/sing/common/observable"
	singservice "github.com/sagernet/sing/service"

	"v2pingo/pkg/parser"
	"v2pingo/pkg/types"
)

// Platform is implemented by the Android app and handed to NewTunnel. Every
// method is called from Go goroutines (never the main thread), so the
// implementation must be thread-safe. The listener passed to the monitor
// methods is a Go-backed object the platform calls back when the default
// network changes.
type Platform interface {
	// OpenTun creates the VpnService TUN from the options JSON
	// ({mtu, addresses, routes, dnsServers, includePackages, excludePackages})
	// and returns its file descriptor.
	OpenTun(optionsJSON string) (int32, error)
	// Protect marks a socket as belonging to the VPN app so its traffic
	// bypasses the tunnel.
	Protect(fd int32) error
	// StartDefaultInterfaceMonitor starts reporting the default network
	// interface through listener.
	StartDefaultInterfaceMonitor(listener InterfaceUpdateListener) error
	// CloseDefaultInterfaceMonitor stops reporting to listener.
	CloseDefaultInterfaceMonitor(listener InterfaceUpdateListener) error
	// GetInterfaces returns the current network interfaces as a JSON array of
	// {name, index, mtu, addresses, flags, type, dns, gateway, metered}.
	GetInterfaces() (string, error)
}

// InterfaceUpdateListener receives default-network changes from the platform.
// The Go side implements it; the platform only calls it.
type InterfaceUpdateListener interface {
	UpdateDefaultInterface(interfaceName string, interfaceIndex int32, isExpensive bool, isConstrained bool)
}

type tunnelConfig struct {
	RawLink      string   `json:"rawLink"`
	BootstrapDNS []string `json:"bootstrapDns"`
}

// Tunnel runs a sing-box VPN: one TUN inbound fed by the platform, routed
// through the given proxy node, with DNS resolved over that node.
type Tunnel struct {
	rawLink      string
	bootstrapDNS string
	node         *types.ProxyConfig
	platform     Platform

	mu      sync.Mutex
	box     *box.Box
	traffic *trafficcontrol.Manager
	running bool
}

// clashServerStub satisfies adapter.ClashServer. The tunnel config only sets
// experimental.clash_api so box.New creates and attaches its traffic manager
// (which counts bytes for routed connections); no HTTP controller is started.
type clashServerStub struct{}

func (clashServerStub) Name() string                                       { return "clash api" }
func (clashServerStub) Start(adapter.StartStage) error                     { return nil }
func (clashServerStub) Close() error                                       { return nil }
func (clashServerStub) Mode() string                                       { return "" }
func (clashServerStub) ModeList() []string                                 { return nil }
func (clashServerStub) SetMode(string)                                     {}
func (clashServerStub) AddModeUpdateHook(*observable.Subscriber[struct{}]) {}

type trafficHolderKey struct{}

type trafficHolder struct {
	manager *trafficcontrol.Manager
}

var clashStubOnce sync.Once

func registerClashStub() {
	clashStubOnce.Do(func() {
		experimental.RegisterClashServerConstructor(func(ctx context.Context, _ sblog.ObservableFactory, _ option.ClashAPIOptions) (adapter.ClashServer, error) {
			if holder, ok := ctx.Value(trafficHolderKey{}).(*trafficHolder); ok {
				holder.manager = singservice.PtrFromContext[trafficcontrol.Manager](ctx)
			}
			return clashServerStub{}, nil
		})
	})
}

// NewTunnel parses configJSON ({"rawLink":"...","bootstrapDns":["..."]}) and
// prepares a tunnel for that share link. Nothing is dialed until Start.
func NewTunnel(configJSON string, platform Platform) (*Tunnel, error) {
	if platform == nil {
		return nil, errors.New("platform is required")
	}
	var cfg tunnelConfig
	if err := json.Unmarshal([]byte(configJSON), &cfg); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}
	rawLink := strings.TrimSpace(cfg.RawLink)
	if rawLink == "" {
		return nil, errors.New("rawLink is required")
	}
	node, err := parser.ParseAndConvert(rawLink, 1)
	if err != nil {
		return nil, fmt.Errorf("invalid config link: %w", err)
	}
	return &Tunnel{
		rawLink:      rawLink,
		bootstrapDNS: pickBootstrapDNS(cfg.BootstrapDNS),
		node:         node,
		platform:     platform,
	}, nil
}

// pickBootstrapDNS picks the resolver used for the proxy server's own domain:
// the first IPv4 address from the platform's system resolvers, else the first
// usable address, else 1.1.1.1.
func pickBootstrapDNS(candidates []string) string {
	var firstValid string
	for _, candidate := range candidates {
		addr, err := netip.ParseAddr(strings.TrimSpace(candidate))
		if err != nil || addr.IsLoopback() || addr.IsUnspecified() || addr.IsMulticast() {
			continue
		}
		if addr.Is4() {
			return addr.String()
		}
		if firstValid == "" {
			firstValid = addr.String()
		}
	}
	if firstValid != "" {
		return firstValid
	}
	return "1.1.1.1"
}

// Start creates and starts the sing-box instance. On Android the platform's
// OpenTun is called while the box starts, which asks the VpnService to
// establish the tunnel. Start blocks until the tunnel is up or failed.
func (t *Tunnel) Start() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.running {
		return errors.New("tunnel is already running")
	}
	registerClashStub()
	holder := &trafficHolder{}
	baseCtx := context.WithValue(context.Background(), trafficHolderKey{}, holder)
	platform := newTunnelPlatform(t.platform)
	ctx := newTunnelContext(baseCtx, platform)
	options, err := buildTunnelOptions(ctx, t.node, t.bootstrapDNS)
	if err != nil {
		return err
	}
	instance, err := box.New(box.Options{Context: ctx, Options: *options})
	if err != nil {
		return fmt.Errorf("create tunnel: %w", err)
	}
	if err := instance.Start(); err != nil {
		_ = instance.Close()
		return fmt.Errorf("start tunnel: %w", err)
	}
	t.box = instance
	t.traffic = holder.manager
	t.running = true
	return nil
}

// Stop closes the tunnel (the TUN fd included). It is safe to call it more
// than once and when the tunnel never started.
func (t *Tunnel) Stop() error {
	t.mu.Lock()
	instance := t.box
	t.box = nil
	t.traffic = nil
	t.running = false
	t.mu.Unlock()
	if instance == nil {
		return nil
	}
	return instance.Close()
}

// Traffic returns the tunnel's byte counters as JSON:
// {"upload":N,"download":N,"connections":M,"running":true}. The totals are
// counted by sing-box's traffic manager for every connection routed through
// the tunnel, and start from zero when the tunnel starts.
func (t *Tunnel) Traffic() string {
	t.mu.Lock()
	running := t.running
	manager := t.traffic
	t.mu.Unlock()
	var upload, download int64
	var connections int
	if running && manager != nil {
		upload, download = manager.Total()
		connections = manager.ConnectionsLen()
	}
	data, err := json.Marshal(struct {
		Upload      int64 `json:"upload"`
		Download    int64 `json:"download"`
		Connections int   `json:"connections"`
		Running     bool  `json:"running"`
	}{upload, download, connections, running})
	if err != nil {
		return `{"upload":0,"download":0,"connections":0,"running":false}`
	}
	return string(data)
}

// exitProbeURLs are queried through the proxy outbound (not the TUN) to learn
// the IP websites see. Each returns the client IP as plain text.
var exitProbeURLs = []string{"https://api.ipify.org", "https://ipv4.icanhazip.com"}

// CheckExit sends an HTTPS request through the proxy outbound and returns the
// exit IP as JSON: {"ip":"1.2.3.4","latencyMs":N} or {"error":"..."}. It
// verifies that the proxy server is reachable and can carry TCP outside the
// TUN path, and does not affect the tunnel traffic counters.
func (t *Tunnel) CheckExit() string {
	t.mu.Lock()
	instance := t.box
	running := t.running
	t.mu.Unlock()
	if !running || instance == nil {
		return `{"error":"tunnel is not running"}`
	}
	var proxy adapter.Outbound
	if candidate, ok := instance.Outbound().Outbound("proxy"); ok {
		proxy = candidate
	} else if candidate, ok := instance.Endpoint().Get("proxy"); ok {
		proxy = candidate
	}
	if proxy == nil {
		return `{"error":"proxy outbound is unavailable"}`
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return proxy.DialContext(ctx, network, M.ParseSocksaddr(address))
		},
		ForceAttemptHTTP2:   false,
		DisableKeepAlives:   true,
		TLSHandshakeTimeout: 8 * time.Second,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport}
	var lastErr error
	for _, probeURL := range exitProbeURLs {
		started := time.Now()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, probeURL, nil)
		if err != nil {
			lastErr = err
			continue
		}
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 128))
		resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("%s returned HTTP %d", probeURL, resp.StatusCode)
			continue
		}
		addr, err := netip.ParseAddr(strings.TrimSpace(string(body)))
		if err != nil {
			lastErr = errors.New("unexpected exit IP response")
			continue
		}
		data, _ := json.Marshal(struct {
			IP        string `json:"ip"`
			LatencyMs int64  `json:"latencyMs"`
		}{addr.String(), time.Since(started).Milliseconds()})
		return string(data)
	}
	message := "exit check failed"
	if lastErr != nil {
		message = lastErr.Error()
	}
	data, _ := json.Marshal(map[string]string{"error": message})
	return string(data)
}

// Running reports whether the tunnel is currently up.
func (t *Tunnel) Running() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.running
}

// Close stops the tunnel and releases it.
func (t *Tunnel) Close() {
	_ = t.Stop()
}

// newTunnelContext builds the sing-box registries for VPN mode: the same
// trimmed protocols as the tester plus the TUN inbound, the DNS transports
// used by the tunnel DNS and the platform interface.
func newTunnelContext(ctx context.Context, platform *tunnelPlatform) context.Context {
	outboundRegistry := outbound.NewRegistry()
	direct.RegisterOutbound(outboundRegistry)
	socks.RegisterOutbound(outboundRegistry)
	shadowsocks.RegisterOutbound(outboundRegistry)
	vmess.RegisterOutbound(outboundRegistry)
	trojan.RegisterOutbound(outboundRegistry)
	vless.RegisterOutbound(outboundRegistry)
	hysteria2.RegisterOutbound(outboundRegistry)

	endpointRegistry := endpoint.NewRegistry()
	wireguard.RegisterEndpoint(endpointRegistry)

	inboundRegistry := inbound.NewRegistry()
	tun.RegisterInbound(inboundRegistry)

	dnsRegistry := dns.NewTransportRegistry()
	transport.RegisterTCP(dnsRegistry)
	transport.RegisterUDP(dnsRegistry)
	transport.RegisterTLS(dnsRegistry)
	transport.RegisterHTTPS(dnsRegistry)
	hosts.RegisterTransport(dnsRegistry)
	local.RegisterTransport(dnsRegistry)

	boxCtx := box.Context(
		ctx,
		inboundRegistry,
		outboundRegistry,
		endpointRegistry,
		dnsRegistry,
		service.NewRegistry(),
		certificate.NewRegistry(),
	)
	return singservice.ContextWith[adapter.PlatformInterface](boxCtx, platform)
}

type tunnelTunOptions struct {
	MTU             int      `json:"mtu"`
	Addresses       []string `json:"addresses"`
	Routes          []string `json:"routes"`
	DNSServers      []string `json:"dnsServers"`
	IncludePackages []string `json:"includePackages"`
	ExcludePackages []string `json:"excludePackages"`
}

// buildTunnelOptions assembles the sing-box options of the VPN mode: a TUN
// inbound with DNS hijacking, the proxy node as the final outbound, a direct
// outbound for private networks and the proxy server's own domain resolution,
// DNS over HTTPS through the proxy for client queries and UDP to the platform's
// resolver (through the direct outbound, which is protected) only for
// resolving the proxy server's domain.
func buildTunnelOptions(ctx context.Context, node *types.ProxyConfig, bootstrapDNS string) (*option.Options, error) {
	// sing-box refuses a DNS detour to an "empty" direct outbound ("detour to
	// an empty direct outbound makes no sense"), so the direct outbound carries
	// a neutral dialer option (no TCP keepalive) to be a valid detour target.
	directOutbound := map[string]any{"type": "direct", "tag": "direct", "disable_tcp_keep_alive": true}

	outbounds := []any{directOutbound}
	endpoints := []any{}
	if node.Endpoint != nil {
		raw, err := singjson.MarshalContext(ctx, node.Endpoint)
		if err != nil {
			return nil, fmt.Errorf("encode proxy endpoint: %w", err)
		}
		endpoints = append(endpoints, json.RawMessage(raw))
	} else {
		raw, err := singjson.MarshalContext(ctx, &node.Options)
		if err != nil {
			return nil, fmt.Errorf("encode proxy outbound: %w", err)
		}
		outbounds = []any{json.RawMessage(raw), directOutbound}
	}

	config := map[string]any{
		"log": map[string]any{"disabled": true, "level": "panic"},
		// Presence of clash_api makes sing-box create and attach its traffic
		// manager; registerClashStub supplies a no-op server for it.
		"experimental": map[string]any{"clash_api": map[string]any{}},
		"dns": map[string]any{
			"servers": []any{
				map[string]any{
					"type":   "https",
					"tag":    "dns-remote",
					"server": "1.1.1.1",
					"detour": "proxy",
				},
				map[string]any{
					"type":   "udp",
					"tag":    "dns-bootstrap",
					"server": bootstrapDNS,
					"detour": "direct",
				},
			},
			"final":   "dns-remote",
			"timeout": "5s",
		},
		"inbounds": []any{
			map[string]any{
				"type":         "tun",
				"tag":          "tun-in",
				"address":      []string{"172.19.0.1/30", "fdfe:dcba:9876::1/126"},
				"mtu":          9000,
				"auto_route":   true,
				"strict_route": true,
				// gVisor is a pure-userspace stack. The mixed/system stack
				// routes TCP through a kernel listener inside this app, which
				// breaks on Android because the app excludes itself from its
				// own VPN (the listener's replies then bypass the TUN), so all
				// app traffic stalls while the tunnel still reports traffic.
				"stack": "gvisor",
			},
		},
		"outbounds": outbounds,
		"route": map[string]any{
			"auto_detect_interface":   true,
			"final":                   "proxy",
			"default_domain_resolver": "dns-bootstrap",
			"rules": []any{
				map[string]any{"action": "sniff"},
				map[string]any{"protocol": "dns", "action": "hijack-dns"},
				map[string]any{"ip_is_private": true, "action": "route", "outbound": "direct"},
			},
		},
	}
	if len(endpoints) > 0 {
		config["endpoints"] = endpoints
	}

	raw, err := json.Marshal(config)
	if err != nil {
		return nil, err
	}
	var options option.Options
	if err := singjson.UnmarshalContext(ctx, raw, &options); err != nil {
		return nil, fmt.Errorf("build tunnel config: %w", err)
	}
	return &options, nil
}
