package rehydrate

import "time"

// Results of one resource after a run. Only a proven restore counts as recovered.
const (
	ResultRecovered    = "recovered"
	ResultNotRecovered = "not_recovered"
	ResultNoBackup     = "no_backup"
	ResultUnknown      = "unknown"
	ResultNoData       = "nothing_to_recover"
)

// Outcome reasons that no item Reason covers.
const (
	ReasonRestoreFailed = "restore_failed"
	ReasonInterrupted   = "interrupted"
	ReasonInProgress    = "in_progress"
	// ReasonBeforeRestore marks a report older than the control plane restore.
	ReasonBeforeRestore = "report_predates_restore"
)

const errInterrupted = "interrupted by a restart"

// OutcomeItem says what is known about one database or volume.
type OutcomeItem struct {
	ID     string `json:"id"`
	Result string `json:"result"`
	Reason string `json:"reason,omitempty"`
	// DataAsOf is the time of the restored backup; later changes are not in it.
	DataAsOf *time.Time `json:"data_as_of,omitempty"`
}

// Outcome is the recovered-versus-lost account of a run.
type Outcome struct {
	// Final is false while the run can still change a result.
	Final        bool `json:"final"`
	Recovered    int  `json:"recovered"`
	NotRecovered int  `json:"not_recovered"`
	NoBackup     int  `json:"no_backup"`
	Unknown      int  `json:"unknown"`
	NoData       int  `json:"nothing_to_recover"`
	// OldestDataAsOf is the oldest backup among the recovered items that recorded one.
	OldestDataAsOf *time.Time    `json:"oldest_data_as_of,omitempty"`
	Items          []OutcomeItem `json:"items"`
}

// BuildOutcome accounts for a run. A plan restored nothing, so it has no outcome.
// trusted is false when the report cannot speak for the data on this server.
func BuildOutcome(rep Report, trusted bool) *Outcome {
	// ref: 9222377379da
	if rep.Mode != ModeRun {
		return nil
	}
	out := &Outcome{Final: rep.State != StateRunning, Items: make([]OutcomeItem, 0, len(rep.Items))}
	for _, it := range rep.Items {
		o := itemOutcome(it)
		if !trusted && o.Result == ResultRecovered {
			o = OutcomeItem{ID: it.ID, Result: ResultUnknown, Reason: ReasonBeforeRestore}
		}
		switch o.Result {
		case ResultRecovered:
			out.Recovered++
			if o.DataAsOf != nil && (out.OldestDataAsOf == nil || o.DataAsOf.Before(*out.OldestDataAsOf)) {
				out.OldestDataAsOf = o.DataAsOf
			}
		case ResultNotRecovered:
			out.NotRecovered++
		case ResultNoBackup:
			out.NoBackup++
		case ResultNoData:
			out.NoData++
		default:
			out.Unknown++
		}
		out.Items = append(out.Items, o)
	}
	return out
}

func itemOutcome(it Item) OutcomeItem {
	o := OutcomeItem{ID: it.ID, Result: ResultUnknown, Reason: it.Reason}
	switch {
	case it.Status == StatusSucceeded || it.Reason == ReasonAlreadyRestored:
		o.Result, o.Reason = ResultRecovered, ""
		if it.Backup != nil {
			at := it.Backup.FinishedAt
			o.DataAsOf = &at
		}
	case it.Status == StatusPlanned || it.Status == StatusRunning:
		o.Reason = ReasonInProgress
	case it.Status == StatusFailed && it.Error == errInterrupted:
		o.Reason = ReasonInterrupted
	case it.Status == StatusFailed:
		o.Result, o.Reason = ResultNotRecovered, ReasonRestoreFailed
	case it.Reason == ReasonNoBackup:
		o.Result = ResultNoBackup
	case it.Reason == ReasonNoBackupsEngine || it.Reason == ReasonBackupEmpty:
		o.Result = ResultNoData
	case it.Reason == ReasonBackupTooOld || it.Reason == ReasonLowDisk || it.Reason == ReasonCanceled || it.Reason == ReasonNewestBackupEmpty:
		o.Result = ResultNotRecovered
	}
	return o
}
