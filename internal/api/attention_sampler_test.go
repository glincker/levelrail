package api

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

func TestAttentionSampleVisibilityAndSilence(t *testing.T) {
	app := attention.Item{ID: "x:web", Kind: "x", Subject: "web", Severity: attention.Critical, Title: "web", Link: "/apps/web/logs", Class: attention.ClassIncident}
	rootOnly := attention.Item{ID: "y:srv", Kind: "y", Subject: "srv", Severity: attention.Critical, Title: "srv", Link: "/nodes", Class: attention.ClassIncident}
	advice := attention.Item{ID: "z:web", Kind: "z", Subject: "web", Severity: attention.Info, Class: attention.ClassRecommendation}
	now := time.Now()
	silences := []store.Silence{{ID: "s1", IssueKey: "y:srv", CreatedBy: "dana", CreatedAt: now}}

	got := attentionSample([]attention.Item{app, rootOnly, advice}, []attention.Item{app}, silences, now)
	if len(got) != 2 {
		t.Fatalf("recommendations are not warnings, got %+v", got)
	}
	if !got[0].ReadVisible || got[0].App != "web" {
		t.Fatalf("app item: %+v", got[0])
	}
	if got[1].ReadVisible || !got[1].Silenced || got[1].SilencedBy != "dana" {
		t.Fatalf("root only item: %+v", got[1])
	}
}

func TestSampleAttentionKeepsEpisodeOpenOnFailedRead(t *testing.T) {
	rt, _ := newTestRouter(t)
	before := rt.attentionReadFailures.Load()
	rt.logger.Warn("api: attention feed: list failed")
	rt.logger.Warn("api: unrelated")
	if got := rt.attentionReadFailures.Load() - before; got != 1 {
		t.Fatalf("failed reads counted = %d, want 1", got)
	}
	if err := rt.sampleAttention(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
}
