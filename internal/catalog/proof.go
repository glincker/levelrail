package catalog

import "time"

// Proof ledger outcomes and the date layout stored in verified.json.
const (
	ProofPass       = "pass"
	ProofFail       = "fail"
	proofDateLayout = "2006-01-02"
)

// Proof states shown by the CLI and the API.
const (
	ProofProven = "proven"
	ProofStale  = "stale"
	ProofFailed = "failed"
	ProofNone   = "none"
)

// Proof is the badge decision for one template.
type Proof struct {
	Status     string
	PassedAt   string
	AgeDays    int
	ImageBytes int64
	FailReason string
}

// ProofAt decides the proof state of rec. Proven needs a record that still
// matches the template, whose latest run passed, on a known date inside window.
// A window of zero or less never proves anything, so a bad setting hides badges
// rather than overclaiming.
func ProofAt(rec VerifiedRecord, matches bool, now time.Time, window time.Duration) Proof {
	// ref: 4cd86796fec5
	p := Proof{PassedAt: rec.PassedAt, ImageBytes: rec.ImageBytes, FailReason: rec.FailReason}
	if rec.LastResult == ProofFail {
		p.Status = ProofFailed
		return p
	}
	if !matches {
		p.Status = ProofNone
		return p
	}
	at, err := time.Parse(proofDateLayout, rec.PassedAt)
	if err != nil {
		p.Status = ProofStale
		return p
	}
	age := now.UTC().Truncate(24 * time.Hour).Sub(at)
	p.AgeDays = int(age.Hours() / 24)
	if window > 0 && age <= window {
		p.Status = ProofProven
	} else {
		p.Status = ProofStale
	}
	return p
}

// ProofFor looks the template up in the committed ledger.
func ProofFor(t Template, now time.Time, window time.Duration) Proof {
	rec, ok := verifiedData[t.ID]
	if !ok {
		return Proof{Status: ProofNone}
	}
	_, matches := VerifiedFor(t)
	return ProofAt(rec, matches, now, window)
}
