package secretsource

import (
	"context"
	"errors"
)

// Health states a reference can be in; none of them carries a value.
const (
	HealthOK          = "ok"
	HealthDenied      = "denied"
	HealthNotFound    = "not_found"
	HealthUnavailable = "unavailable"
)

// RefHealth is one reference and whether it resolves right now.
type RefHealth struct {
	Ref    string `json:"ref"`
	Status string `json:"status"`
}

// CheckRefs resolves each reference once and reports only its state, so an
// expired token or moved path shows up before a deploy needs the value.
func (r *Resolver) CheckRefs(ctx context.Context, refs []Ref) []RefHealth {
	out := make([]RefHealth, 0, len(refs))
	for _, ref := range refs {
		out = append(out, RefHealth{Ref: ref.String(), Status: healthOf(r.resolveDiscard(ctx, ref))})
	}
	return out
}

func (r *Resolver) resolveDiscard(ctx context.Context, ref Ref) error {
	_, err := r.Resolve(ctx, ref)
	return err
}

func healthOf(err error) string {
	switch {
	case err == nil:
		return HealthOK
	case errors.Is(err, ErrDenied):
		return HealthDenied
	case errors.Is(err, ErrNotFound):
		return HealthNotFound
	default:
		return HealthUnavailable
	}
}
