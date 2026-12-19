package otlpingest

import (
	"math"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/telemetry"
)

// Edge states. There is no state meaning healthy without evidence: a sample
// cut short with no error seen is unknown.
const (
	EdgeOK      = "ok"
	EdgeErrors  = "errors"
	EdgeUnknown = "unknown"
)

const spanStatusError = 2

// MapEdge is the observed traffic from one app to another.
type MapEdge struct {
	From       string
	To         string
	Calls      int
	Errors     int
	ErrorShare float64
	P50Ms      float64
	P95Ms      float64
	State      string
}

// BuildServiceMap folds call spans into app to app edges. Apps come only from
// the stored resource id (stamped from the ingest key), never from attributes.
// One call is one caller span per callee, so a callee repeating a parent id
// cannot inflate the count; latency is the caller's own span.
func BuildServiceMap(spans []telemetry.CallSpan, truncated bool) []MapEdge {
	// ref: 4d05289e0b11
	type pair struct{ from, to string }
	type id struct {
		pair
		trace, parent string
	}
	type call struct {
		durNs  int64
		failed bool
	}
	calls := map[id]*call{}
	for _, s := range spans {
		from, ok1 := appOf(s.ParentResourceID)
		to, ok2 := appOf(s.ResourceID)
		if !ok1 || !ok2 || from == to {
			continue
		}
		k := id{pair{from, to}, s.TraceID, s.ParentID}
		c := calls[k]
		if c == nil {
			c = &call{durNs: max(s.ParentEndNs-s.ParentStartNs, 0), failed: s.ParentStatusCode == spanStatusError}
			calls[k] = c
		}
		c.failed = c.failed || s.StatusCode == spanStatusError
	}
	durs := map[pair][]int64{}
	failed := map[pair]int{}
	for k, c := range calls {
		durs[k.pair] = append(durs[k.pair], c.durNs)
		if c.failed {
			failed[k.pair]++
		}
	}
	out := make([]MapEdge, 0, len(durs))
	for p, d := range durs {
		e := MapEdge{From: p.from, To: p.to, Calls: len(d), Errors: failed[p], State: EdgeOK}
		e.P50Ms, e.P95Ms = percentileMillis(d, 0.50), percentileMillis(d, 0.95)
		e.ErrorShare = float64(e.Errors) / float64(e.Calls)
		switch {
		case e.Errors > 0:
			e.State = EdgeErrors
		case truncated:
			e.State = EdgeUnknown
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].From != out[j].From {
			return out[i].From < out[j].From
		}
		return out[i].To < out[j].To
	})
	return out
}

func appOf(resourceID string) (string, bool) {
	name, ok := strings.CutPrefix(resourceID, "service:")
	return name, ok && name != ""
}

// percentileMillis is the nearest rank percentile q of d, which it sorts. Both
// edge percentiles come from one pass over the same spans, so they agree.
func percentileMillis(d []int64, q float64) float64 {
	sort.Slice(d, func(i, j int) bool { return d[i] < d[j] })
	i := int(math.Ceil(q*float64(len(d)))) - 1
	return float64(d[max(i, 0)]) / 1e6
}
