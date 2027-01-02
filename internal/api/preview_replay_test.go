package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/rehearsal"
	"github.com/glincker/levelrail/internal/reqinspect"
)

type previewReplayFake map[string]reqinspect.ReplayResult

func (f previewReplayFake) ReplaySafe(_ context.Context, _ *reqinspect.Record, target reqinspect.SafeTarget, _ func(string) string, _ ...string) (reqinspect.ReplayResult, error) {
	return f[target.Owner], nil
}

func TestPreviewReplayFromReport(t *testing.T) {
	record := &reqinspect.Record{
		Method: http.MethodGet, Path: "/x", RawQuery: "q=secretquery",
		Header: http.Header{"X-Custom": {"secretheader"}},
	}
	tests := []struct {
		name    string
		records []*reqinspect.Record
		preview reqinspect.ReplayResult
		verdict rehearsal.Verdict
		differs int
	}{
		{"same", []*reqinspect.Record{record}, reqinspect.ReplayResult{Status: 200, Body: `{"a":"secretpreview"}`}, rehearsal.VerdictSame, 0},
		{"status", []*reqinspect.Record{record}, reqinspect.ReplayResult{Status: 500}, rehearsal.VerdictDifferent, 1},
		{"shape", []*reqinspect.Record{record}, reqinspect.ReplayResult{Status: 200, Body: `{"b":"secretpreview"}`}, rehearsal.VerdictDifferent, 1},
		{"nothing eligible", []*reqinspect.Record{{Method: http.MethodPost, Path: "/x"}}, reqinspect.ReplayResult{}, rehearsal.VerdictInconclusive, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fake := previewReplayFake{"live": {Status: 200, Body: `{"a":"secretlive"}`}, "pre": tc.preview}
			got := previewReplayFrom(rehearsal.Do(context.Background(), fake, rehearsal.Run{
				Records: tc.records,
				Old:     reqinspect.SafeTarget{Owner: "live"},
				New:     reqinspect.SafeTarget{Owner: "pre"},
			}, rehearsal.DefaultOptions()))
			if got.Verdict != tc.verdict || got.Differs != tc.differs || got.Counts.Differs != tc.differs {
				t.Fatalf("verdict %s differs %d counts %+v", got.Verdict, got.Differs, got.Counts)
			}
			raw, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(raw), "secret") {
				t.Fatalf("report carries captured data: %s", raw)
			}
		})
	}
}
