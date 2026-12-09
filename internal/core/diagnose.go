package core

import (
	"context"

	"github.com/glincker/levelrail/internal/core/adapt"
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
