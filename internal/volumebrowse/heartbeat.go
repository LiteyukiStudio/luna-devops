package volumebrowse

import (
	"context"
	"os"
	"time"
)

const (
	DefaultIdleTimeout      = 5 * time.Minute
	MinIdleTimeout          = 30 * time.Second
	MaxIdleTimeout          = 30 * time.Minute
	DefaultIdlePollInterval = 10 * time.Second
	DefaultHeartbeatPath    = "/tmp/.luna-browse-heartbeat"
)

// TouchHeartbeat updates or creates the heartbeat file so browse-serve knows
// the read-only helper Pod is actively being used.
func TouchHeartbeat(heartbeatPath string) error {
	if heartbeatPath == "" {
		return nil
	}
	now := time.Now()
	if err := os.Chtimes(heartbeatPath, now, now); err == nil {
		return nil
	}
	return os.WriteFile(heartbeatPath, []byte(now.UTC().Format(time.RFC3339Nano)+"\n"), 0o600)
}

// ServeIdle keeps the helper Pod alive until ctx is cancelled or the heartbeat
// file has been idle for at least idleTimeout.
func ServeIdle(ctx context.Context, heartbeatPath string, idleTimeout, pollInterval time.Duration) error {
	if idleTimeout <= 0 {
		idleTimeout = DefaultIdleTimeout
	}
	if pollInterval <= 0 {
		pollInterval = DefaultIdlePollInterval
	}
	if pollInterval > idleTimeout {
		pollInterval = idleTimeout
	}
	startedAt := time.Now()
	_ = TouchHeartbeat(heartbeatPath)

	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			lastActive := startedAt
			if heartbeatPath != "" {
				if info, err := os.Stat(heartbeatPath); err == nil && info.ModTime().After(lastActive) {
					lastActive = info.ModTime()
				}
			}
			if time.Since(lastActive) >= idleTimeout {
				return nil
			}
		}
	}
}
