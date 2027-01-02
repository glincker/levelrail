package api

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

// sftpScanFailed is the single answer to a host key scan that did not produce a key.
const sftpScanFailed = "could not read a host key from that server"

// callerLimiter remembers recent call times per caller. Entries older than a minute are dropped on each call.
type callerLimiter struct {
	mu   sync.Mutex
	seen map[string][]time.Time
}

// The limits on outbound probes, so one caller cannot use either as a port scanner.
var (
	sftpScanLimiter    = &callerLimiter{seen: map[string][]time.Time{}}
	targetCheckLimiter = &callerLimiter{seen: map[string][]time.Time{}}
)

func (rt *Router) allowSFTPScan(r *http.Request) bool {
	return rt.allowPerMinute(r, sftpScanLimiter, runtimesettings.KeyBackupSFTPScanPerMinute)
}

func (rt *Router) allowTargetCheck(r *http.Request) bool {
	return rt.allowPerMinute(r, targetCheckLimiter, runtimesettings.KeyBackupTargetCheckPerMinute)
}

func (rt *Router) allowPerMinute(r *http.Request, l *callerLimiter, setting string) bool {
	limit := 10
	if rt.runtimeSettings != nil {
		limit = rt.runtimeSettings.Limit(context.Background(), setting)
	}
	a := rt.accessActor(r)
	key := fmt.Sprintf("%p|%s:%s", rt, a.kind, a.id)
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	recent := l.seen[key][:0]
	for _, t := range l.seen[key] {
		if now.Sub(t) < time.Minute {
			recent = append(recent, t)
		}
	}
	if len(recent) >= limit {
		l.seen[key] = recent
		return false
	}
	l.seen[key] = append(recent, now)
	return true
}
