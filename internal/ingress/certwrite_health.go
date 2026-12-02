package ingress

import (
	"path"
	"sort"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/failure"
)

// CertWriteFailure is the newest unrecovered certificate write error for one domain.
type CertWriteFailure struct {
	Domain string
	// Class is the failure class code, for example disk_full.
	Class string
	Error string
	At    time.Time
}

// CertWriteHealth remembers the last failed certificate write per domain until a
// later write for that domain succeeds, so the doctor and alerts can say why renewals stopped.
type CertWriteHealth struct {
	mu   sync.Mutex
	fail map[string]CertWriteFailure
}

// NewCertWriteHealth returns an empty tracker.
func NewCertWriteHealth() *CertWriteHealth {
	return &CertWriteHealth{fail: map[string]CertWriteFailure{}}
}

var defaultCertWriteHealth = NewCertWriteHealth()

// DefaultCertWriteHealth is the process-wide tracker SQLiteStorage reports into.
func DefaultCertWriteHealth() *CertWriteHealth { return defaultCertWriteHealth }

// Record notes the outcome of one write of key. A nil err clears the domain.
func (h *CertWriteHealth) Record(key string, err error, now time.Time) {
	domain := path.Base(path.Dir(key))
	h.mu.Lock()
	defer h.mu.Unlock()
	if err == nil {
		delete(h.fail, domain)
		return
	}
	class := failure.CodeUnknown
	if got, ok := failure.Classify(failure.Input{Status: "failed", Error: err.Error()}, failure.Options{}); ok {
		class = got.Code
	}
	h.fail[domain] = CertWriteFailure{Domain: domain, Class: string(class), Error: err.Error(), At: now}
}

// Failures lists the unrecovered failures, sorted by domain.
func (h *CertWriteHealth) Failures() []CertWriteFailure {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]CertWriteFailure, 0, len(h.fail))
	for _, f := range h.fail {
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Domain < out[j].Domain })
	return out
}
