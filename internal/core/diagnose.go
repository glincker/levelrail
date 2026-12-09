package core

import (
	"context"

	"github.com/glincker/levelrail/internal/core/adapt"
	"github.com/glincker/levelrail/internal/core/api"
	"github.com/glincker/levelrail/internal/diagnose"
)

// Diagnose runs the active diagnosis decider; a failing decider yields an empty result so callers show no guess.
func Diagnose(ctx context.Context, in diagnose.Input) diagnose.Result {
	// ref: f5d866b7b757
	d, err := Get().Diagnosis.Diagnose(ctx, adapt.DiagnoseInput(in))
	if err != nil {
		return diagnose.Result{Confidence: diagnose.ConfidenceNone}
	}
	return adapt.DiagnosisToResult(d)
}

// DiagnoseMany runs the active diagnosis decider once for a whole list; a failure yields empty results.
func DiagnoseMany(ctx context.Context, in []diagnose.Input) []diagnose.Result {
	out := make([]diagnose.Result, len(in))
	conv := make([]api.DiagnoseInput, len(in))
	for i, x := range in {
		conv[i] = adapt.DiagnoseInput(x)
	}
	res, err := Get().Diagnosis.DiagnoseMany(ctx, conv)
	for i := range out {
		if err != nil || len(res) != len(in) {
			out[i] = diagnose.Result{Confidence: diagnose.ConfidenceNone}
			continue
		}
		out[i] = adapt.DiagnosisToResult(res[i])
	}
	return out
}
