package dbadvisor

import (
	"context"
	"encoding/json"

	"github.com/glincker/levelrail/internal/dbviewer"
)

const mongoDocs = "https://www.mongodb.com/docs/manual/reference/operator/aggregation/"

type mongoRow struct {
	Kind   string `json:"kind"`
	NS     string `json:"ns"`
	Index  string `json:"index"`
	Since  string `json:"since"`
	Scans  int64  `json:"scans"`
	Docs   int64  `json:"docs"`
	Check  string `json:"check"`
	Reason string `json:"reason"`
}

// buildMongo turns the advisor script's lines into findings. A check refused on many collections is said once.
func buildMongo(docs []json.RawMessage, th Thresholds) []Finding {
	// ref: fe56512328d4
	var out []Finding
	skipped := map[string]bool{}
	for _, d := range docs {
		var r mongoRow
		if json.Unmarshal(d, &r) != nil {
			continue
		}
		switch r.Kind {
		case "unused_index":
			object := CleanName(r.NS + "." + r.Index)
			out = append(out, Finding{
				ID: "unused_index:" + object, Kind: KindUnusedIndex, Severity: SeverityWarn,
				Title:      "Index has not been used since the server started",
				Object:     object,
				Evidence:   map[string]any{"table": CleanName(r.NS), "stats_since": r.Since},
				Suggestion: "Check a full business cycle of uptime, then consider dropping this index with dropIndex." + branchNote,
				Docs:       mongoDocs + "indexStats/",
			})
		case "collscan":
			if r.Docs < th.SeqScanMinRows {
				continue
			}
			ns := CleanName(r.NS)
			out = append(out, Finding{
				ID: "high_seq_scan:" + ns, Kind: KindSeqScan, Severity: SeverityWarn,
				Title:      "Collection is read by collection scans",
				Object:     ns,
				Evidence:   map[string]any{"collection_scans": r.Scans, "documents": r.Docs},
				Suggestion: "Find the filters that read this collection, check them with explain, and add an index that matches them." + branchNote,
				Docs:       mongoDocs + "collStats/",
			})
		case "not_checked":
			if !skipped[r.Check] {
				skipped[r.Check] = true
				out = append(out, failedCheck(r.Check, &dbviewer.QueryError{Message: r.Reason}))
			}
		}
	}
	return out
}

func mongoFindings(ctx context.Context, t dbviewer.Target) ([]json.RawMessage, bool, []Finding) {
	res, err := t.RunMongoAdvisor(ctx)
	if err != nil {
		return nil, false, []Finding{failedCheck("collections", err)}
	}
	return res.Documents, res.Truncated, nil
}
