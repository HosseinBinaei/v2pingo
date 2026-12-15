package tester

import (
	"context"
	"fmt"
	"net"
	"time"

	"v2pingo/pkg/types"
)

const (
	precheckAttempts   = 2
	precheckRetryDelay = 100 * time.Millisecond
)

// ShouldSkipPrecheck reports whether phase-1 TCP probing is meaningless for
// the given protocol. UDP-based transports (WireGuard, Hysteria2) never
// complete a TCP handshake, and local outbounds (direct) have no remote
// server, so they must go directly to phase 2.
func ShouldSkipPrecheck(cfg types.ProxyConfig) bool {
	switch cfg.Protocol {
	case "wireguard", "hysteria2", "direct":
		return true
	default:
		return false
	}
}

// TCPPrecheck is phase 1 (method A): a cheap raw TCP dial to the proxy's own
// Host:Port without building a sing-box instance. A flaky path can drop a
// single SYN, so it makes up to two short attempts within the same timeout
// budget before rejecting the node. A nil return means the node is worth
// testing end-to-end in phase 2; any error means fail fast here.
func TCPPrecheck(ctx context.Context, cfg types.ProxyConfig, timeout time.Duration) error {
	if ShouldSkipPrecheck(cfg) {
		return nil
	}
	if cfg.Host == "" || cfg.Port == 0 {
		return fmt.Errorf("precheck: empty target %q", cfg.Target())
	}
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	preCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var lastErr error
	for attempt := 0; attempt < precheckAttempts; attempt++ {
		if preCtx.Err() != nil {
			if lastErr == nil {
				lastErr = preCtx.Err()
			}
			break
		}
		remainingAttempts := precheckAttempts - attempt
		remaining := time.Until(deadlineOf(preCtx))
		attemptTimeout := remaining / time.Duration(remainingAttempts)
		if attemptTimeout <= 0 {
			if lastErr == nil {
				lastErr = preCtx.Err()
			}
			break
		}
		attemptCtx, cancelAttempt := context.WithTimeout(preCtx, attemptTimeout)
		dialer := &net.Dialer{Timeout: attemptTimeout}
		conn, err := dialer.DialContext(attemptCtx, "tcp", cfg.Target())
		cancelAttempt()
		if err == nil {
			_ = conn.Close()
			return nil
		}
		lastErr = err
		if attempt+1 >= precheckAttempts || preCtx.Err() != nil {
			break
		}
		timer := time.NewTimer(precheckRetryDelay)
		select {
		case <-preCtx.Done():
			timer.Stop()
			if lastErr == nil {
				lastErr = preCtx.Err()
			}
			return fmt.Errorf("precheck: %w", lastErr)
		case <-timer.C:
		}
	}
	if lastErr == nil {
		lastErr = preCtx.Err()
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("dial failed")
	}
	return fmt.Errorf("precheck: %w", lastErr)
}

func deadlineOf(ctx context.Context) time.Time {
	if deadline, ok := ctx.Deadline(); ok {
		return deadline
	}
	return time.Now().Add(2 * time.Second)
}

// precheckTimeout caps the cheap phase-1 probe so dead nodes fail fast
// instead of consuming the full end-to-end timeout.
func precheckTimeout(timeout time.Duration) time.Duration {
	const maxPrecheck = 2 * time.Second
	if timeout <= 0 {
		return maxPrecheck
	}
	if timeout < maxPrecheck {
		return timeout
	}
	return maxPrecheck
}
