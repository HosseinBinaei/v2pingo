package types

import (
	"net"
	"strconv"
	"time"

	"github.com/sagernet/sing-box/option"
)

// Quality classifies the outcome of a proxy test. It distinguishes a healthy
// node from one that only works intermittently, a core/configuration error
// (where the proxy itself was never dialed), and a node whose TCP endpoint was
// unreachable during the cheap precheck phase.
const (
	QualityHealthy     = "healthy"
	QualityFlaky       = "flaky"
	QualityDead        = "dead"
	QualityCoreError   = "core-error"
	QualityUnreachable = "unreachable"
)

// ProxyConfig holds normalized configuration details for a parsed proxy node.
type ProxyConfig struct {
	Index    int
	Protocol string // "vless", "vmess", "trojan", "shadowsocks", "socks", "hysteria2", "wireguard"
	Host     string
	Port     uint16
	RawLink  string
	Options  option.Outbound
	// Endpoint is set for protocols that sing-box exposes as endpoints instead
	// of outbounds (currently WireGuard). When it is non-nil the node is tested
	// through the endpoint manager and Options is ignored.
	Endpoint *option.Endpoint
}

// Target returns the formatted host:port string for the proxy destination.
// net.JoinHostPort brackets IPv6 literals so the result is dialable.
func (c ProxyConfig) Target() string {
	return net.JoinHostPort(c.Host, strconv.Itoa(int(c.Port)))
}

// TestResult represents the outcome of an end-to-end connectivity test for a proxy node.
type TestResult struct {
	Config     ProxyConfig
	Success    bool
	StatusCode int
	// Latency is the median (p50) latency of successful probes. It remains
	// populated for single-probe results for backwards compatibility.
	Latency time.Duration
	Error   error

	// Probe statistics. Attempts is the number of HTTP probes that actually
	// ran (it can be smaller than the configured count after an early stop and
	// includes timed-out or failed probes); Successes counts HTTP 2xx probes.
	Attempts    int
	Successes   int
	SuccessRate float64 // 0..1, Successes / Attempts

	// Latency distribution over successful probes.
	P50Latency time.Duration
	P95Latency time.Duration
	MinLatency time.Duration
	MaxLatency time.Duration
	Jitter     time.Duration // standard deviation of successful probe latencies
	TTFB       time.Duration // median time to response headers

	// Quality is one of QualityHealthy, QualityFlaky, QualityDead,
	// QualityCoreError or QualityUnreachable.
	Quality string
	// FailureKind categorizes the underlying error: timeout, tls, dns,
	// http-status, core, precheck, network, connect, flaky, ...
	FailureKind string
	// CoreError is true when the sing-box core rejected the configuration
	// before any network probe could be made.
	CoreError bool
	// LastError keeps the last probe error even when enough earlier probes
	// succeeded for the node to count as healthy.
	LastError string
}

// Is2xx reports whether the recorded HTTP status is a successful 2xx response.
func (r TestResult) Is2xx() bool {
	return r.StatusCode >= 200 && r.StatusCode < 300
}

// SpeedResult is the outcome of one post-run download/upload throughput test
// against a proxy configuration. Speeds are in bytes per second. It carries
// only sanitized metrics plus the parsed config; the raw share link stays in
// Config.RawLink and is never written to detail rows.
type SpeedResult struct {
	Config           ProxyConfig
	Success          bool
	DownloadSuccess  bool
	DownloadSpeedBps float64
	DownloadBytes    int64
	DownloadDuration time.Duration
	DownloadError    string
	UploadSuccess    bool
	UploadSpeedBps   float64
	UploadBytes      int64
	UploadDuration   time.Duration
	UploadError      string
}
