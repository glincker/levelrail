// Package transfer counts a server's monthly network bytes against its provider allowance.
package transfer

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

// Direction values: what the provider bills.
const (
	DirectionOutbound = "outbound"
	DirectionTotal    = "total"
)

const (
	gigabyte  = 1_000_000_000
	dayLayout = "2006-01-02"
	// firstLookback bounds the first read of a server with no cursor.
	firstLookback = time.Hour
	// forecastMinimum is the shortest tracked time a forecast is drawn from.
	forecastMinimum = 24 * time.Hour
)

// Store is the persistence accounting needs.
type Store interface {
	ListNodes(ctx context.Context) ([]store.Node, error)
	GetTransferPlan(ctx context.Context, nodeID string) (store.TransferPlan, bool, error)
	ListTransferPlans(ctx context.Context) ([]store.TransferPlan, error)
	SetTransferPlan(ctx context.Context, p store.TransferPlan) error
	GetTransferState(ctx context.Context, nodeID string) (store.TransferState, bool, error)
	RecordTransfer(ctx context.Context, s store.TransferState, days []store.TransferDay) error
	SumTransfer(ctx context.Context, nodeID, fromDay string) (rx, tx int64, err error)
	PruneTransferDays(ctx context.Context, beforeDay string) error
}

// Metrics reads the host byte counters.
type Metrics interface {
	Query(ctx context.Context, resourceID, metric string, from, to time.Time) ([]telemetry.Sample, error)
}

// Service accounts and reports transfer.
type Service struct {
	Store   Store
	Metrics Metrics
	// LocalID is the node id the control plane host records under when it has no node row.
	LocalID string
	Logger  *slog.Logger
	Now     func() time.Time
	// HistoryDays is how long day rows are kept; nil or 0 keeps them all.
	HistoryDays func(ctx context.Context) int
}

// Usage is one server's current billing period.
type Usage struct {
	NodeID        string
	Plan          store.TransferPlan
	HasPlan       bool
	Tracked       bool
	Since         time.Time
	PeriodStart   time.Time
	PeriodEnd     time.Time
	Rx, Tx        int64
	UsedBytes     int64
	ForecastBytes *int64
}

func (s *Service) now() time.Time {
	// ref: 3f1f7b11e92e
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// PeriodStart is the last billing day at or before now, at 00:00 UTC.
func PeriodStart(now time.Time, billingDay int) time.Time {
	day := min(max(billingDay, 1), 28)
	start := time.Date(now.Year(), now.Month(), day, 0, 0, 0, 0, time.UTC)
	if start.After(now) {
		start = start.AddDate(0, -1, 0)
	}
	return start
}

// reading is one pair of cumulative counters.
type reading struct {
	at     time.Time
	rx, tx int64
}

// delta treats a counter that went backwards as restarted from zero.
func delta(prev, cur int64) int64 {
	if cur < prev {
		return cur
	}
	return cur - prev
}

func accumulate(state store.TransferState, readings []reading) (store.TransferState, []store.TransferDay) {
	var days []store.TransferDay
	for _, r := range readings {
		d := r.at.Format(dayLayout)
		if len(days) == 0 || days[len(days)-1].Day != d {
			days = append(days, store.TransferDay{Day: d})
		}
		days[len(days)-1].Rx += delta(state.LastRx, r.rx)
		days[len(days)-1].Tx += delta(state.LastTx, r.tx)
		state.LastRx, state.LastTx, state.LastAt = r.rx, r.tx, r.at.Format(time.RFC3339Nano)
	}
	return state, days
}

func (s *Service) readings(ctx context.Context, nodeID string, from, to time.Time) ([]reading, error) {
	id := "node:" + nodeID
	rx, err := s.Metrics.Query(ctx, id, telemetry.MetricHostNetRxBytes, from, to)
	if err != nil {
		return nil, fmt.Errorf("transfer: query received bytes: %w", err)
	}
	tx, err := s.Metrics.Query(ctx, id, telemetry.MetricHostNetTxBytes, from, to)
	if err != nil {
		return nil, fmt.Errorf("transfer: query sent bytes: %w", err)
	}
	sent := make(map[int64]float64, len(tx))
	for _, v := range tx {
		sent[v.Timestamp.UnixNano()] = v.Value
	}
	var out []reading
	for _, v := range rx {
		t, ok := sent[v.Timestamp.UnixNano()]
		if ok && v.Timestamp.After(from) {
			out = append(out, reading{at: v.Timestamp.UTC(), rx: int64(v.Value), tx: int64(t)})
		}
	}
	slices.SortFunc(out, func(a, b reading) int { return a.at.Compare(b.at) })
	return out, nil
}

// Collect adds the bytes moved since the last run for one server.
func (s *Service) Collect(ctx context.Context, nodeID string) error {
	state, ok, err := s.Store.GetTransferState(ctx, nodeID)
	if err != nil {
		return err
	}
	now := s.now()
	from := now.Add(-firstLookback)
	if ok {
		if from, err = time.Parse(time.RFC3339Nano, state.LastAt); err != nil {
			return fmt.Errorf("transfer: parse cursor: %w", err)
		}
	}
	readings, err := s.readings(ctx, nodeID, from, now)
	if err != nil || len(readings) == 0 {
		return err
	}
	if !ok {
		first := readings[0]
		at := first.at.Format(time.RFC3339Nano)
		state = store.TransferState{NodeID: nodeID, Since: at, LastAt: at, LastRx: first.rx, LastTx: first.tx}
		readings = readings[1:]
	}
	next, days := accumulate(state, readings)
	return s.Store.RecordTransfer(ctx, next, days)
}

// Tick collects every server.
func (s *Service) Tick(ctx context.Context) error {
	nodes, err := s.Store.ListNodes(ctx)
	if err != nil {
		return fmt.Errorf("transfer: list nodes: %w", err)
	}
	ids := make([]string, 0, len(nodes)+1)
	for _, n := range nodes {
		ids = append(ids, n.ID)
	}
	if !slices.Contains(ids, s.LocalID) {
		ids = append(ids, s.LocalID)
	}
	var errs []error
	for _, id := range ids {
		if err := s.Collect(ctx, id); err != nil {
			errs = append(errs, err)
		}
	}
	if s.HistoryDays != nil {
		if days := s.HistoryDays(ctx); days > 0 {
			if err := s.Store.PruneTransferDays(ctx, s.now().AddDate(0, 0, -days).Format(dayLayout)); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// Usage reports the current billing period of one server.
func (s *Service) Usage(ctx context.Context, nodeID string) (Usage, error) {
	u := Usage{NodeID: nodeID}
	plan, has, err := s.Store.GetTransferPlan(ctx, nodeID)
	if err != nil {
		return u, err
	}
	if !has {
		plan.BillingDay, plan.Direction = 1, DirectionOutbound
	}
	u.Plan, u.HasPlan = plan, has
	now := s.now()
	u.PeriodStart = PeriodStart(now, plan.BillingDay)
	u.PeriodEnd = u.PeriodStart.AddDate(0, 1, 0)
	state, tracked, err := s.Store.GetTransferState(ctx, nodeID)
	if err != nil || !tracked {
		return u, err
	}
	u.Tracked = true
	u.Since, _ = time.Parse(time.RFC3339Nano, state.Since)
	if u.Rx, u.Tx, err = s.Store.SumTransfer(ctx, nodeID, u.PeriodStart.Format(dayLayout)); err != nil {
		return u, err
	}
	u.UsedBytes = u.Tx
	if plan.Direction == DirectionTotal {
		u.UsedBytes += u.Rx
	}
	from := u.PeriodStart
	if u.Since.After(from) {
		from = u.Since
	}
	if elapsed := now.Sub(from); elapsed >= forecastMinimum {
		f := u.UsedBytes + int64(float64(u.UsedBytes)/elapsed.Seconds()*u.PeriodEnd.Sub(now).Seconds())
		u.ForecastBytes = &f
	}
	return u, nil
}

// AllowanceBytes is the plan in bytes, 0 without one.
func (u Usage) AllowanceBytes() int64 {
	if !u.HasPlan {
		return 0
	}
	return u.Plan.AllowanceGB * gigabyte
}

// Alert reports whether the period used warnPercent of the allowance or is forecast to pass it.
func (u Usage) Alert(warnPercent int) bool {
	limit := u.AllowanceBytes()
	if limit <= 0 {
		return false
	}
	if warnPercent > 0 && float64(u.UsedBytes) >= float64(limit)*float64(warnPercent)/100 {
		return true
	}
	return u.ForecastBytes != nil && *u.ForecastBytes > limit
}
