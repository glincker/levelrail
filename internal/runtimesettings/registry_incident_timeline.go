package runtimesettings

import (
	"context"
	"time"
)

// Incident change timeline bounds.
const (
	KeyIncidentTimelinePadding = "incidents.timeline_padding"
	KeyIncidentTimelineMaxRows = "incidents.timeline_max_rows"
)

func init() {
	// ref: bf8c8d80f72a
	Register(Definition{
		Key: KeyIncidentTimelinePadding, Category: CategoryObservability, Kind: KindDuration, Default: "1h", Env: "APP_INCIDENT_TIMELINE_PADDING", Apply: ApplyLive,
		CheckValue: durationRangeCheck(time.Minute, 24*time.Hour),
		Title:      "Incident timeline: lead time", Description: "How far before an incident started the change timeline looks, from 1m to 24h.",
	})
	registerLimitInt(KeyIncidentTimelineMaxRows, "APP_INCIDENT_TIMELINE_MAX_ROWS", "100", "Incident timeline: rows per source", "Most rows each source returns for the time before impact and again for the time during it, from 5 to 499.", 5, 499)
}

// IncidentTimelineLimits returns the live lead time and per source row cap; a nil service serves env then defaults.
func (s *Service) IncidentTimelineLimits(ctx context.Context) (padding time.Duration, maxRows int) {
	return s.Duration(ctx, KeyIncidentTimelinePadding), s.Int(ctx, KeyIncidentTimelineMaxRows)
}
