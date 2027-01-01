package reconcile

import (
	"slices"

	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/kit/untrusted"
)

// RedactConditions returns a copy safe to store and show: a driver error can carry a stored value or credential.
func RedactConditions(conditions []Condition) []Condition {
	out := slices.Clone(conditions)
	for i := range out {
		if out[i].Message != "" {
			out[i].Message = secretmask.RedactText(untrusted.Redact(secretmask.Mask(out[i].Message)))
		}
	}
	return out
}
