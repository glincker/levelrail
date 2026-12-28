package monitor

import "context"

// States of a monitor that is not probed because its app is down on purpose.
const (
	StateAppStopped = "app_stopped"
	StateAppAsleep  = "app_asleep"
)

// SkipFunc returns StateAppStopped, StateAppAsleep or "" to probe. It must return "" when unsure.
type SkipFunc func(ctx context.Context, m Monitor) string

// Skipped reports whether state means the monitor is deliberately not probed.
func Skipped(state string) bool { return state == StateAppStopped || state == StateAppAsleep }

// skipProbe drops any open down or unknown state of a skipped monitor without a transition,
// so it pages nobody and starts clean when the app is back.
func (s *Service) skipProbe(ctx context.Context, m Monitor) bool {
	// ref: 018f88f97410
	if s.skipFn == nil {
		return false
	}
	reason := s.skipFn(ctx, m)
	if reason == "" {
		s.clearSkip(m.ID)
		return false
	}
	s.unknownMu.Lock()
	if s.skipped == nil {
		s.skipped = map[string]string{}
	}
	s.skipped[m.ID] = reason
	delete(s.unknown, m.ID)
	s.unknownMu.Unlock()
	s.tracker.Forget(m.ID)
	// Same cleanup as a delete: alert state tied to the monitor must clear.
	if s.onDel != nil {
		s.onDel(m.ID)
	}
	return true
}

func (s *Service) skipState(id string) string {
	s.unknownMu.Lock()
	defer s.unknownMu.Unlock()
	return s.skipped[id]
}

func (s *Service) clearSkip(id string) {
	s.unknownMu.Lock()
	defer s.unknownMu.Unlock()
	delete(s.skipped, id)
}
