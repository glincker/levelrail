package policy

import (
	"slices"
	"time"
)

// Exception waives one rule for one app until ExpiresAt.
type Exception struct {
	ID        int64
	Rule      string
	Reason    string
	CreatedBy string
	ExpiresAt time.Time
}

// Active reports whether the exception still holds; it ends exactly at ExpiresAt.
func (e Exception) Active(now time.Time) bool { return e.ExpiresAt.After(now) }

// Exceptable reports whether a rule can be waived. The signature rule is also
// enforced where images start, so a waiver would not hold there.
func Exceptable(rule string) bool {
	// ref: 07bf06ee056b
	return rule != RuleRequireSignature && slices.Contains(RuleIDs(), rule)
}

// ApplyExceptions splits vs into what still counts and what an active exception
// waives. ex holds the exceptions of the one app vs was found on.
func ApplyExceptions(vs []Violation, ex []Exception, now time.Time) (open, excepted []Violation) {
	for _, v := range vs {
		if _, ok := ExceptionFor(v.Rule, ex, now); ok {
			excepted = append(excepted, v)
		} else {
			open = append(open, v)
		}
	}
	return open, excepted
}

// ExceptionFor returns the active exception for rule that lasts longest.
func ExceptionFor(rule string, ex []Exception, now time.Time) (Exception, bool) {
	var best Exception
	found := false
	for _, e := range ex {
		if e.Rule == rule && Exceptable(rule) && e.Active(now) && (!found || e.ExpiresAt.After(best.ExpiresAt)) {
			best, found = e, true
		}
	}
	return best, found
}
