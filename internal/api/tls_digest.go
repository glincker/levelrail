package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

const (
	tlsDigestTick        = time.Minute
	tlsDigestMinGap      = 6 * 24 * time.Hour // a restart in the send hour never repeats a digest
	tlsDigestRenewedDays = 7
	tlsDigestTestWait    = time.Minute
	tlsDigestSendTimeout = 30 * time.Second
	auditActionTLSDigest = "tls_digest.test"
)

// tlsDigestStore keeps when the last digest went out; reached by type assertion.
type tlsDigestStore interface {
	GetTLSDigestLastSent(ctx context.Context) (time.Time, error)
	ClaimTLSDigest(ctx context.Context, prev, now time.Time) (bool, error)
	ReleaseTLSDigest(ctx context.Context, claimed, prev time.Time) error
}

// tlsDigestInput is everything one digest reports.
type tlsDigestInput struct {
	Now      time.Time
	DaysOut  int
	Expiring []tlsExpiryEvent
	Renewed  []string
	Failed   []tlsServedHost
	Mismatch []tlsServedHost
}

// renderTLSDigest writes the plain text summary sent to the channels.
func renderTLSDigest(in tlsDigestInput) string {
	// ref: e2567f439920
	var b strings.Builder
	fmt.Fprintf(&b, "Levelrail certificate digest: next %d days\n", in.DaysOut)
	fmt.Fprintf(&b, "Expiring: %d\n", len(in.Expiring))
	for _, e := range in.Expiring {
		left := int(e.NotAfter.Sub(in.Now).Hours() / 24)
		state := fmt.Sprintf("in %d days", left)
		if e.NotAfter.Before(in.Now) {
			state = "expired"
		}
		fmt.Fprintf(&b, "- %s (%s) %s on %s\n", e.Name, tlsICSKindLabel[e.Kind], state, e.NotAfter.UTC().Format("2006-01-02"))
	}
	fmt.Fprintf(&b, "Renewed in the last %d days: %d\n", tlsDigestRenewedDays, len(in.Renewed))
	for _, n := range in.Renewed {
		fmt.Fprintf(&b, "- %s\n", n)
	}
	fmt.Fprintf(&b, "Failed checks: %d\n", len(in.Failed))
	for _, h := range in.Failed {
		fmt.Fprintf(&b, "- %s: %s\n", h.Host, h.Status)
	}
	fmt.Fprintf(&b, "Served mismatches: %d\n", len(in.Mismatch))
	for _, h := range in.Mismatch {
		fmt.Fprintf(&b, "- %s\n", h.Host)
	}
	return b.String()
}

// buildTLSDigest gathers the digest from the stored certificates and the last served check.
func (rt *Router) buildTLSDigest(ctx context.Context, now time.Time) (tlsDigestInput, error) {
	days := rt.runtimeSettings.Int(ctx, runtimesettings.KeyTLSDigestDaysAhead)
	in := tlsDigestInput{Now: now, DaysOut: days}
	events, err := rt.tlsExpiryEvents(ctx, now)
	if err != nil {
		return in, err
	}
	horizon := now.AddDate(0, 0, days)
	for _, e := range events {
		if !e.NotAfter.After(horizon) {
			in.Expiring = append(in.Expiring, e)
		}
	}
	if lib, ok := rt.domainTLSCert.(tlsLibraryStore); ok {
		certs, err := lib.ListTLSLibraryCerts(ctx)
		if err != nil {
			return in, err
		}
		for _, c := range certs {
			if c.ActiveVersion > 1 && now.Sub(c.Active.CreatedAt) <= tlsDigestRenewedDays*24*time.Hour {
				in.Renewed = append(in.Renewed, c.Name)
			}
		}
	}
	st := rt.tlsServed()
	st.mu.Lock()
	hosts := slices.Clone(st.last.Hosts)
	st.mu.Unlock()
	for _, h := range hosts {
		switch h.Status {
		case tlsServedError, tlsServedNotCovered:
			in.Failed = append(in.Failed, h)
		case tlsServedMismatch:
			in.Mismatch = append(in.Mismatch, h)
		}
	}
	return in, nil
}

// sendTLSDigest sends text to each chosen channel and returns how many accepted it.
func (rt *Router) sendTLSDigest(ctx context.Context, text string) (sent int, failed []string, err error) {
	sender, ok := rt.notificationChannelTester.(alerting.NoticeSender)
	if !ok || rt.notificationChannels == nil {
		return 0, nil, fmt.Errorf("notification channels are not configured on this control plane")
	}
	for _, id := range rt.runtimeSettings.List(ctx, runtimesettings.KeyTLSDigestChannelIDs) {
		ch, gerr := rt.notificationChannels.GetNotificationChannel(ctx, id)
		if gerr != nil || !ch.Enabled || ch.ProjectID != "" {
			failed = append(failed, id)
			continue
		}
		sctx, cancel := context.WithTimeout(ctx, tlsDigestSendTimeout)
		serr := sender.SendSystemNotice(sctx, *ch, text)
		cancel()
		if serr != nil {
			rt.logger.Warn("api: certificate digest send failed", slog.String("channel", id), slog.String("error", serr.Error()))
			failed = append(failed, id)
			continue
		}
		sent++
	}
	return sent, failed, nil
}

type tlsDigestTestResponse struct {
	Sent   int      `json:"sent"`
	Failed []string `json:"failed"`
}

var tlsDigestLastTest sync.Map

// handleTestTLSDigest sends the current digest now, once a minute, even while the weekly send is off.
func (rt *Router) handleTestTLSDigest(w http.ResponseWriter, r *http.Request) {
	if v, ok := tlsDigestLastTest.Load(rt); ok && time.Since(v.(time.Time)) < tlsDigestTestWait {
		writeError(w, http.StatusTooManyRequests, "a test digest went out less than a minute ago")
		return
	}
	if len(rt.runtimeSettings.List(r.Context(), runtimesettings.KeyTLSDigestChannelIDs)) == 0 {
		writeError(w, http.StatusBadRequest, "choose at least one notification channel for the digest first")
		return
	}
	tlsDigestLastTest.Store(rt, time.Now())
	in, err := rt.buildTLSDigest(r.Context(), time.Now().UTC())
	if err != nil {
		rt.internalError(w, "api: certificate digest: build failed", err)
		return
	}
	sent, failed, err := rt.sendTLSDigest(r.Context(), renderTLSDigest(in))
	if err != nil {
		writeError(w, http.StatusNotImplemented, err.Error())
		return
	}
	rt.auditTLSCalendarDetail(r, auditActionTLSDigest, map[string]string{"sent": strconv.Itoa(sent), "failed": strconv.Itoa(len(failed))}, http.StatusOK)
	if failed == nil {
		failed = []string{}
	}
	writeJSON(w, http.StatusOK, tlsDigestTestResponse{Sent: sent, Failed: failed})
}

// tlsDigestDue reports whether the weekly digest should go out at now.
func tlsDigestDue(now, lastSent time.Time, weekday, hour int) bool {
	return int(now.Weekday()) == weekday && now.Hour() == hour && now.Sub(lastSent) >= tlsDigestMinGap
}

// StartTLSDigest sends the weekly certificate digest; it stays off until the setting is on.
func (rt *Router) StartTLSDigest(ctx context.Context) {
	go func() {
		t := time.NewTicker(tlsDigestTick)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			rt.runTLSDigestTick(ctx, time.Now())
		}
	}()
}

func (rt *Router) runTLSDigestTick(ctx context.Context, now time.Time) {
	if !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyTLSDigestEnabled) {
		return
	}
	state, ok := rt.domainTLSCert.(tlsDigestStore)
	if !ok {
		return
	}
	last, err := state.GetTLSDigestLastSent(ctx)
	if err != nil {
		rt.logger.Warn("api: certificate digest: read state failed", slog.String("error", err.Error()))
		return
	}
	if !tlsDigestDue(now, last, rt.runtimeSettings.Int(ctx, runtimesettings.KeyTLSDigestWeekday), rt.runtimeSettings.Int(ctx, runtimesettings.KeyTLSDigestHour)) {
		return
	}
	// The claim is one conditional write, so only one control plane sends this week's digest.
	claimed, err := state.ClaimTLSDigest(ctx, last, now.UTC())
	if err != nil || !claimed {
		if err != nil {
			rt.logger.Warn("api: certificate digest: claim failed", slog.String("error", err.Error()))
		}
		return
	}
	release := func() {
		if err := state.ReleaseTLSDigest(ctx, now.UTC(), last); err != nil {
			rt.logger.Warn("api: certificate digest: release failed", slog.String("error", err.Error()))
		}
	}
	in, err := rt.buildTLSDigest(ctx, now.UTC())
	if err != nil {
		rt.logger.Warn("api: certificate digest: build failed", slog.String("error", err.Error()))
		release()
		return
	}
	sent, _, err := rt.sendTLSDigest(ctx, renderTLSDigest(in))
	if err != nil || sent == 0 {
		if err != nil {
			rt.logger.Warn("api: certificate digest: send failed", slog.String("error", err.Error()))
		}
		release()
	}
}
