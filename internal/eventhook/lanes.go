package eventhook

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// maxLanes bounds how many receivers are sent to at once.
const maxLanes = 8

// drainTimeout bounds queueing of already emitted events at shutdown.
const drainTimeout = 5 * time.Second

// lanes keeps at most one sender per receiver, which keeps its order and stops a row being sent twice.
type lanes struct {
	mu   sync.Mutex
	busy map[string]bool
	last string
	wg   sync.WaitGroup
}

func (l *lanes) free(id string) bool {
	// ref: c6c0b2f1db1c
	l.mu.Lock()
	defer l.mu.Unlock()
	return !l.busy[id] && len(l.busy) < maxLanes
}

func (l *lanes) claim(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.busy == nil {
		l.busy = map[string]bool{}
	}
	l.busy[id] = true
}

func (l *lanes) release(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.busy, id)
}

// dispatch starts a sender for every idle receiver with due rows and returns without waiting.
// Only one goroutine may call it at a time.
func (s *Service) dispatch(ctx context.Context) {
	now := store.FormatAuditTime(s.d.Now())
	ids, err := s.d.Store.ListDueEventWebhookIDs(ctx, now)
	if err != nil {
		s.d.Logger.Warn("eventhook: list due webhooks", slog.String("error", err.Error()))
		return
	}
	// Start after the receiver served last, so none waits for ever when all lanes are taken.
	start, found := slices.BinarySearch(ids, s.lanes.last)
	if found {
		start++
	}
	for i := range ids {
		id := ids[(start+i)%len(ids)]
		if !s.lanes.free(id) {
			continue
		}
		due, err := s.d.Store.ListDueEventDeliveriesFor(ctx, id, now, s.d.Config.BatchSize)
		if err != nil {
			s.d.Logger.Warn("eventhook: list due deliveries", slog.String("webhook", id), slog.String("error", err.Error()))
			continue
		}
		s.lanes.claim(id)
		s.lanes.last = id
		s.lanes.wg.Add(1)
		go func() {
			defer s.lanes.wg.Done()
			defer s.lanes.release(id)
			s.sendLane(ctx, due)
		}()
	}
}

func (s *Service) sendLane(ctx context.Context, due []store.EventWebhookDelivery) {
	for _, dl := range due {
		if ctx.Err() != nil {
			return
		}
		began := time.Now()
		// A send in flight finishes and is recorded at shutdown, so it is not sent again after restart.
		ok := s.attempt(context.WithoutCancel(ctx), dl)
		// A slow failure gives the lane back instead of holding it for the whole batch.
		if !ok && time.Since(began) >= s.d.Config.SendTimeout/2 {
			return
		}
	}
}

// deliverDue dispatches and waits for the started senders.
func (s *Service) deliverDue(ctx context.Context) {
	s.dispatch(ctx)
	s.lanes.wg.Wait()
}

// drainIntake queues events still buffered when the service stops.
func (s *Service) drainIntake(ctx context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), drainTimeout)
	defer cancel()
	for ctx.Err() == nil {
		select {
		case e := <-s.intake:
			s.fanOut(ctx, e)
		default:
			return
		}
	}
}
