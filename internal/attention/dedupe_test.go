package attention

import (
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func ids(items []Item) map[string]bool {
	out := map[string]bool{}
	for _, it := range items {
		out[it.ID] = true
	}
	return out
}

func TestBuild_FailedDeployListedOnce(t *testing.T) {
	var app apiclient.AppStatusEntry
	app.Name = "web"
	app.Status.Variant, app.Status.Reason = "destructive", "ExitedDuringReadiness"
	var failed apiclient.FailedDeployResource
	failed.ServiceName, failed.Reason = "web", "ExitedDuringReadiness"
	in := Input{Apps: []apiclient.AppStatusEntry{app}, Failed: []apiclient.FailedDeployResource{failed}}

	got := Build(in)
	if len(got) != 1 || got[0].ID != "deploy:web" {
		t.Fatalf("same attempt: got %+v", got)
	}
	if muted := dropCovered(buildAll(in)[1:]); len(muted) != 1 || muted[0].ID != "app:web" {
		t.Fatalf("muted deploy item must bring the app item back: %+v", muted)
	}
	in.Apps[0].Status.Reason = "CrashLoopBackOff"
	if got := ids(Build(in)); !got["app:web"] || !got["deploy:web"] {
		t.Fatalf("unrelated condition must still show: %v", got)
	}
}

func TestBuild_FullDiskListedOnce(t *testing.T) {
	status := apiclient.SystemStatusResource{DataDirTotalBytes: 100, DataDirFreeBytes: 2}
	capacity := func(subject, severity string) apiclient.AttentionFeedItem {
		return apiclient.AttentionFeedItem{
			ID: KindNodeCapacity + ":" + subject, Kind: KindNodeCapacity, Subject: subject,
			Severity: severity, Params: map[string]string{"cause": "disk"},
		}
	}
	tests := []struct {
		name string
		feed apiclient.AttentionFeedItem
		want int
	}{
		{"local node covers the data dir", capacity(localNodeSubject, Critical), 1},
		{"another node still shows", capacity("worker", Critical), 2},
		{"a milder item does not hide a critical disk", capacity(localNodeSubject, Warning), 2},
	}
	for _, tt := range tests {
		got := Build(Input{Status: status, Feed: []apiclient.AttentionFeedItem{tt.feed}})
		if len(got) != tt.want {
			t.Errorf("%s: got %+v", tt.name, got)
		}
	}
}
