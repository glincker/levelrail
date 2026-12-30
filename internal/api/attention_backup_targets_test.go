package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

func TestBackupTargetAttentionItem(t *testing.T) {
	t.Parallel()
	rt, _ := newTestRouter(t)
	if err := rt.backupTargets.SaveBackupTarget(t.Context(), store.BackupTarget{ID: "bt1", Name: "offsite", Provider: "s3", Bucket: "b"}); err != nil {
		t.Fatalf("save target: %v", err)
	}
	probe := &backup.TargetProbe{}
	rt.SetBackupTargetHealth(probe)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/attention", nil)

	rt.recordBackupTargetTest(context.Background(), "bt1", errors.New("secret detail"))
	items := rt.backupTargetAttentionItems(req, []string{AbilityRead})
	if len(items) != 1 || items[0].Kind != attention.KindBackupTargetFailing || items[0].Subject != "bt1" {
		t.Fatalf("items = %+v, want one for bt1", items)
	}

	rt.recordBackupTargetTest(context.Background(), "bt1", nil)
	if items := rt.backupTargetAttentionItems(req, []string{AbilityRead}); len(items) != 0 {
		t.Errorf("after a passing test items = %+v", items)
	}
}

func TestCanceledBackupTargetTestIsNotRecorded(t *testing.T) {
	t.Parallel()
	rt := &Router{}
	probe := &backup.TargetProbe{}
	rt.SetBackupTargetHealth(probe)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rt.recordBackupTargetTest(ctx, "bt1", context.Canceled)
	if got := probe.Failing(); len(got) != 0 {
		t.Errorf("failing = %v, want nothing recorded", got)
	}
}
