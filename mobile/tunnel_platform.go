package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync"

	"github.com/sagernet/sing-box/adapter"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	tun "github.com/sagernet/sing-tun"
	"github.com/sagernet/sing/common/control"
	"github.com/sagernet/sing/common/logger"
	"github.com/sagernet/sing/common/x/list"
)

var (
	_ adapter.PlatformInterface   = (*tunnelPlatform)(nil)
	_ tun.DefaultInterfaceMonitor = (*tunnelMonitor)(nil)
)

// tunnelPlatform adapts the small Platform interface implemented by the app
// to the platform interface sing-box expects from a mobile client. It mirrors
// the subset of libbox's implementation a VPN needs: TUN creation through
// VpnService, socket protection, the default-interface monitor and interface
// enumeration. Everything else returns a safe "not supported" value.
type tunnelPlatform struct {
	platform Platform

	mu               sync.Mutex
	networkManager   adapter.NetworkManager
	myTunName        string
	myTunAddresses   []netip.Addr
	defaultInterface *control.Interface
	isExpensive      bool
	isConstrained    bool
}

func newTunnelPlatform(platform Platform) *tunnelPlatform {
	return &tunnelPlatform{platform: platform}
}

func (p *tunnelPlatform) Initialize(networkManager adapter.NetworkManager) error {
	p.mu.Lock()
	p.networkManager = networkManager
	p.mu.Unlock()
	return nil
}

func (p *tunnelPlatform) UsePlatformAutoDetectInterfaceControl() bool { return true }

func (p *tunnelPlatform) AutoDetectInterfaceControl(fd int) error {
	return p.platform.Protect(int32(fd))
}

func (p *tunnelPlatform) UsePlatformInterface() bool { return true }

func (p *tunnelPlatform) OpenInterface(options *tun.Options, platformOptions option.TunPlatformOptions) (tun.Tun, error) {
	// BuildAutoRouteRanges(true) keeps the default routes as 0.0.0.0/0 and
	// ::/0, which is what VpnService.Builder.addRoute expects.
	routeRanges, err := options.BuildAutoRouteRanges(true)
	if err != nil {
		return nil, fmt.Errorf("build auto route ranges: %w", err)
	}
	dnsServers, err := options.DNSServerAddress()
	if err != nil {
		return nil, fmt.Errorf("resolve DNS addresses: %w", err)
	}
	addresses := make([]string, 0, len(options.Inet4Address)+len(options.Inet6Address))
	var tunAddresses []netip.Addr
	for _, prefix := range options.Inet4Address {
		addresses = append(addresses, prefix.String())
		tunAddresses = append(tunAddresses, prefix.Addr())
	}
	for _, prefix := range options.Inet6Address {
		addresses = append(addresses, prefix.String())
		tunAddresses = append(tunAddresses, prefix.Addr())
	}
	routes := make([]string, 0, len(routeRanges))
	for _, prefix := range routeRanges {
		routes = append(routes, prefix.String())
	}
	dns := make([]string, 0, len(dnsServers))
	for _, addr := range dnsServers {
		dns = append(dns, addr.String())
	}
	request := tunnelTunOptions{
		MTU:             int(options.MTU),
		Addresses:       addresses,
		Routes:          routes,
		DNSServers:      dns,
		IncludePackages: append([]string{}, options.IncludePackage...),
		ExcludePackages: append([]string{}, options.ExcludePackage...),
	}
	raw, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	fd, err := p.platform.OpenTun(string(raw))
	if err != nil {
		return nil, fmt.Errorf("open tun: %w", err)
	}
	name, err := tunNameFromFd(int(fd))
	if err != nil {
		closeFD(int(fd))
		return nil, fmt.Errorf("query tun name: %w", err)
	}

	// The fd returned by the platform belongs to Go from here on; sing-tun
	// closes it when the tunnel closes.
	options.Name = name
	options.FileDescriptor = int(fd)
	if options.InterfaceMonitor != nil {
		options.InterfaceMonitor.RegisterMyInterface(name)
	}
	p.mu.Lock()
	p.myTunName = name
	p.myTunAddresses = tunAddresses
	p.mu.Unlock()

	instance, err := tun.New(*options)
	if err != nil {
		closeFD(int(fd))
		return nil, err
	}
	return instance, nil
}

func (p *tunnelPlatform) ProcessPlatformOptions(options option.TunPlatformOptions) error {
	return nil
}

func (p *tunnelPlatform) UsePlatformDefaultInterfaceMonitor() bool { return true }

func (p *tunnelPlatform) CreateDefaultInterfaceMonitor(logger logger.Logger) tun.DefaultInterfaceMonitor {
	return &tunnelMonitor{platform: p, logger: logger}
}

func (p *tunnelPlatform) UsePlatformNetworkInterfaces() bool { return true }

type platformInterfaceInfo struct {
	Name      string   `json:"name"`
	Index     int      `json:"index"`
	MTU       int      `json:"mtu"`
	Addresses []string `json:"addresses"`
	Flags     int      `json:"flags"`
	Type      int      `json:"type"`
	DNS       []string `json:"dns"`
	Gateway   []string `json:"gateway"`
	Metered   bool     `json:"metered"`
}

func (p *tunnelPlatform) NetworkInterfaces() ([]adapter.NetworkInterface, error) {
	raw, err := p.platform.GetInterfaces()
	if err != nil {
		return nil, err
	}
	var items []platformInterfaceInfo
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil, fmt.Errorf("invalid interfaces: %w", err)
	}
	p.mu.Lock()
	myTunName := p.myTunName
	defaultInterface := p.defaultInterface
	expensive := p.isExpensive
	constrained := p.isConstrained
	p.mu.Unlock()

	out := make([]adapter.NetworkInterface, 0, len(items))
	for _, item := range items {
		addresses := make([]netip.Prefix, 0, len(item.Addresses))
		for _, value := range item.Addresses {
			if prefix, err := netip.ParsePrefix(value); err == nil {
				addresses = append(addresses, prefix)
			}
		}
		gateways := make([]netip.Addr, 0, len(item.Gateway))
		for _, value := range item.Gateway {
			if addr, err := netip.ParseAddr(value); err == nil {
				gateways = append(gateways, addr.Unmap().WithZone(""))
			}
		}
		isDefault := myTunName != "" && item.Name != myTunName &&
			defaultInterface != nil && item.Index == defaultInterface.Index
		out = append(out, adapter.NetworkInterface{
			Interface: control.Interface{
				Index:     item.Index,
				MTU:       item.MTU,
				Name:      item.Name,
				Flags:     net.Flags(item.Flags),
				Addresses: addresses,
			},
			Type:        C.InterfaceType(item.Type),
			DNSServers:  append([]string{}, item.DNS...),
			Gateways:    gateways,
			Expensive:   item.Metered || (isDefault && expensive),
			Constrained: isDefault && constrained,
		})
	}
	return out, nil
}

func (p *tunnelPlatform) UnderNetworkExtension() bool { return false }

func (p *tunnelPlatform) NetworkExtensionIncludeAllNetworks() bool { return false }

func (p *tunnelPlatform) ClearDNSCache() {}

func (p *tunnelPlatform) RequestPermissionForWIFIState() error { return nil }

func (p *tunnelPlatform) ReadWIFIState(ctx context.Context) adapter.WIFIState {
	return adapter.WIFIState{}
}

func (p *tunnelPlatform) UsePlatformConnectionOwnerFinder() bool { return false }

func (p *tunnelPlatform) FindConnectionOwner(request *adapter.FindConnectionOwnerRequest) (*adapter.ConnectionOwner, error) {
	return nil, errors.New("connection owner lookup is not supported")
}

func (p *tunnelPlatform) UsePlatformWIFIMonitor() bool { return false }

func (p *tunnelPlatform) UsePlatformNotification() bool { return false }

func (p *tunnelPlatform) SendNotification(notification *adapter.Notification) error { return nil }

func (p *tunnelPlatform) CancelNotification(identifier string, typeID int32) error { return nil }

func (p *tunnelPlatform) MyInterfaceAddress() []netip.Addr {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]netip.Addr{}, p.myTunAddresses...)
}

func (p *tunnelPlatform) UsePlatformNeighborResolver() bool { return false }

func (p *tunnelPlatform) StartNeighborMonitor(listener adapter.NeighborUpdateListener) error {
	return nil
}

func (p *tunnelPlatform) CloseNeighborMonitor(listener adapter.NeighborUpdateListener) error {
	return nil
}

func (p *tunnelPlatform) UsePlatformShell() bool { return false }

func (p *tunnelPlatform) CheckPlatformShell() error { return nil }

func (p *tunnelPlatform) OpenShellSession(user *adapter.PlatformUser, command string, env []string, term string, rows int32, cols int32) (adapter.ShellSession, error) {
	return nil, errors.New("shell is not supported")
}

func (p *tunnelPlatform) LookupUser(username string) (*adapter.PlatformUser, error) {
	return nil, errors.New("user lookup is not supported")
}

func (p *tunnelPlatform) LookupSFTPServer() (string, error) {
	return "", errors.New("sftp server is not supported")
}

func (p *tunnelPlatform) ReadSystemSSHHostKey() ([]byte, error) {
	return nil, errors.New("ssh host key is not supported")
}

func (p *tunnelPlatform) TailscaleHostname() string { return "" }

func (p *tunnelPlatform) UsePlatformBridge() bool { return false }

func (p *tunnelPlatform) CreateBridge(options adapter.BridgeOptions) (adapter.BridgeSession, error) {
	return nil, errors.New("bridge is not supported")
}

// tunnelMonitor turns the platform's default-network callbacks into the
// tun.DefaultInterfaceMonitor sing-box asks for when auto_detect_interface is
// enabled (mirrors libbox's platformDefaultInterfaceMonitor).
type tunnelMonitor struct {
	platform *tunnelPlatform
	logger   logger.Logger

	mu               sync.Mutex
	callbacks        list.List[tun.DefaultInterfaceUpdateCallback]
	myInterfaces     []string
	defaultInterface *control.Interface
	initialized      bool
}

func (m *tunnelMonitor) Start() error {
	return m.platform.platform.StartDefaultInterfaceMonitor(m)
}

func (m *tunnelMonitor) Close() error {
	return m.platform.platform.CloseDefaultInterfaceMonitor(m)
}

func (m *tunnelMonitor) DefaultInterface() *control.Interface {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.defaultInterface
}

func (m *tunnelMonitor) OverrideAndroidVPN() bool { return false }

func (m *tunnelMonitor) AndroidVPNEnabled() bool { return false }

func (m *tunnelMonitor) RegisterCallback(callback tun.DefaultInterfaceUpdateCallback) *list.Element[tun.DefaultInterfaceUpdateCallback] {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.callbacks.PushBack(callback)
}

func (m *tunnelMonitor) UnregisterCallback(element *list.Element[tun.DefaultInterfaceUpdateCallback]) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.callbacks.Remove(element)
}

func (m *tunnelMonitor) RegisterMyInterface(interfaceName string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.myInterfaces = append(m.myInterfaces, interfaceName)
}

func (m *tunnelMonitor) MyInterfaces() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string{}, m.myInterfaces...)
}

// UpdateDefaultInterface is the InterfaceUpdateListener method the platform
// calls when the default network changes (index -1 means no network). The
// update runs on a fresh goroutine because it calls back into Java
// (GetInterfaces) from a Java callback: re-entering Go on that same Android
// thread can trip the cgo stack split bug (golang/go#68760). libbox hops
// goroutines the same way; waiting here keeps the call synchronous.
func (m *tunnelMonitor) UpdateDefaultInterface(interfaceName string, interfaceIndex int32, isExpensive bool, isConstrained bool) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		m.updateDefaultInterface(interfaceName, interfaceIndex, isExpensive, isConstrained)
	}()
	<-done
}

func (m *tunnelMonitor) updateDefaultInterface(interfaceName string, interfaceIndex int32, isExpensive bool, isConstrained bool) {
	m.platform.mu.Lock()
	m.platform.isExpensive = isExpensive
	m.platform.isConstrained = isConstrained
	networkManager := m.platform.networkManager
	m.platform.mu.Unlock()

	if networkManager != nil {
		if err := networkManager.UpdateInterfaces(); err != nil && m.logger != nil {
			m.logger.Error("update interfaces: ", err)
		}
	}

	m.mu.Lock()
	if interfaceIndex < 0 || networkManager == nil {
		m.defaultInterface = nil
		m.initialized = true
		callbacks := m.callbacks.Array()
		m.mu.Unlock()
		m.platform.mu.Lock()
		m.platform.defaultInterface = nil
		m.platform.mu.Unlock()
		for _, callback := range callbacks {
			callback(nil, 0)
		}
		return
	}
	newInterface, err := networkManager.InterfaceFinder().ByIndex(int(interfaceIndex))
	if err != nil {
		m.mu.Unlock()
		if m.logger != nil {
			m.logger.Error("find updated interface ", interfaceName, ": ", err)
		}
		return
	}
	oldInterface := m.defaultInterface
	if m.initialized && oldInterface != nil && oldInterface.Name == newInterface.Name && oldInterface.Index == newInterface.Index {
		m.mu.Unlock()
		return
	}
	m.defaultInterface = newInterface
	m.initialized = true
	callbacks := m.callbacks.Array()
	m.mu.Unlock()

	m.platform.mu.Lock()
	m.platform.defaultInterface = newInterface
	m.platform.mu.Unlock()
	for _, callback := range callbacks {
		callback(newInterface, 0)
	}
}
