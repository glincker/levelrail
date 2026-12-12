package policy

import (
	"fmt"
	"strings"
	"time"
)

func evalProvenRestore(r Rule, s Subject) []Violation {
	// ref: 3cdc08e778bb
	b := s.Backup
	if b == nil || len(b.Proofs) == 0 {
		return nil
	}
	hours := b.ProofWindowHours
	if r.Limit > 0 {
		hours = r.Limit
	}
	now := b.Now
	if now.IsZero() {
		now = time.Now()
	}
	window := time.Duration(hours * float64(time.Hour))
	var missing []string
	for _, res := range b.Proofs {
		if res.LastSuccess.IsZero() || now.Sub(res.LastSuccess) > window {
			missing = append(missing, res.Name)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	list := strings.Join(missing, ", ")
	return []Violation{{Code: CodeProvenRestore,
		Message:    fmt.Sprintf("no passed restore drill within the last %g hours for: %s", hours, list),
		NextAction: "Run a restore drill for the app (levelrail-cli apps drill <app>), wait for it to pass, then deploy again."}}
}
