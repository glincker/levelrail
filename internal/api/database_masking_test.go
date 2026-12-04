package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/dbbranch"
	"github.com/glincker/levelrail/internal/dbmask"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type maskExecFake struct {
	ids         int
	sameCluster bool
	fail        bool
	targets     []string
}

func (f *maskExecFake) SQL(_ context.Context, container, script string) (string, error) {
	f.targets = append(f.targets, container)
	if strings.HasPrefix(script, "SELECT json_build_object") {
		return `{"columns":[{"s":"public","t":"users","c":"email","type":"text","kind":"r"}],"matviews":[]}`, nil
	}
	if script == clusterIDSQL {
		f.ids++
		if f.sameCluster || f.ids == 1 {
			return "100\n", nil
		}
		return "200\n", nil
	}
	if f.fail {
		return "", errors.New("duplicate key (email)=(real@person.test)")
	}
	return "levelrail_mask|0|3\n", nil
}

type maskDumpFake struct{}

func (maskDumpFake) Dump(context.Context, string, string, bool) (io.ReadCloser, string, error) {
	return io.NopCloser(strings.NewReader("dump")), "snapshot", nil
}
func (maskDumpFake) Restore(_ context.Context, _, _ string, r io.Reader) error {
	_, err := io.Copy(io.Discard, r)
	return err
}

type maskRuntimeFake struct{ docker.Runtime }

func (maskRuntimeFake) InspectByName(context.Context, string) (*docker.ContainerState, error) {
	return nil, nil
}
func (maskRuntimeFake) RemoveNetwork(context.Context, string) error { return nil }
func (maskRuntimeFake) ListByPrefix(context.Context, string) ([]docker.ContainerState, error) {
	return nil, nil
}
func (maskRuntimeFake) RemoveVolume(context.Context, string) error { return nil }

func saveEmailRule(t *testing.T, db *store.DB, name string) {
	t.Helper()
	rows, err := dbmask.ToStored([]dbmask.Rule{{Schema: "public", Table: "users", Column: "email", Transform: dbmask.FakeEmail}}, newBranchID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.SaveMaskingRuleset(context.Background(), store.MaskingRuleset{ID: "rs1", DatabaseName: name, CreatedAt: "t"}, rows); err != nil {
		t.Fatal(err)
	}
}

func TestMaskingRulesRoundTripAndRefusals(t *testing.T) {
	rt, db, cookie, cl := newLiveBranchRouter(t)
	rt.databaseMasker = &maskExecFake{}
	if w := branchDo(t, rt, cookie, http.MethodPost, "/api/v1/databases/main/branches", `{"name":"copy","mode":"anonymized"}`); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "masking_rules_required") {
		t.Errorf("anonymized without rules = %d %s", w.Code, w.Body)
	}
	body := `{"rules":[{"table":"users","column":"email","transform":"fake_email"},{"table":"users","column":"note","transform":"fixed","value":"x"}]}`
	if w := branchDo(t, rt, cookie, http.MethodPut, "/api/v1/databases/main/masking", body); w.Code != http.StatusOK {
		t.Fatalf("put = %d %s", w.Code, w.Body)
	}
	w := branchDo(t, rt, cookie, http.MethodGet, "/api/v1/databases/main/masking", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"fake_email"`) || !strings.Contains(w.Body.String(), `"version":1`) {
		t.Fatalf("get = %d %s", w.Code, w.Body)
	}
	if w := branchDo(t, rt, cookie, http.MethodPut, "/api/v1/databases/main/masking", `{"rules":[{"table":"users","column":"email","transform":"shuffle"}]}`); w.Code != http.StatusBadRequest {
		t.Errorf("bad transform = %d", w.Code)
	}
	if w := branchDo(t, rt, cookie, http.MethodPost, "/api/v1/databases/main/branches", `{"name":"copy","mode":"anonymized","backup_id":"b1"}`); w.Code != http.StatusBadRequest {
		t.Errorf("anonymized from backup = %d %s", w.Code, w.Body)
	}
	if w := branchDo(t, rt, cookie, http.MethodPost, "/api/v1/databases/main/branches", `{"name":"copy","mode":"anonymized"}`); w.Code != http.StatusAccepted {
		t.Errorf("anonymized = %d %s", w.Code, w.Body)
	}
	if row, err := db.GetDatabaseBranch(context.Background(), "copy"); err != nil || row.RulesetVersion != 1 || row.RulesetID == "" {
		t.Errorf("row = %+v %v", row, err)
	}
	_ = cl
	ctx := context.Background()
	owner := store.User{ID: "user_mask", Email: "mask@example.com", DisplayName: "O", Abilities: []string{AbilityRoot}, CreatedAt: time.Now()}
	if err := db.CreateUser(ctx, owner); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "agent", Name: "agent", TokenHash: hashToken("mask-agent"), Abilities: []string{AbilityRoot}, OwnerUserID: owner.ID, AgentName: "bot"}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPut, "/api/v1/databases/main/masking", strings.NewReader(`{"rules":[]}`))
	req.Header.Set("Authorization", "Bearer mask-agent")
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("agent weakening = %d %s", rec.Code, rec.Body)
	}
}

func TestMaskedBranchClonesThenMasksOnlyTheCopy(t *testing.T) {
	maskedRebuildPoll = time.Millisecond
	for _, tc := range []struct{ fail, stale bool }{{false, false}, {true, false}, {false, true}} {
		fail := tc.fail
		rt, db, _ := newBranchRouter(t, nil)
		ex := &maskExecFake{fail: fail, sameCluster: tc.stale}
		rt.databaseMasker = ex
		rt.execRuntime = func(string) (docker.Runtime, error) { return maskRuntimeFake{}, nil }
		rt.branchCloner = &routerBranchCloner{rt: rt, dumper: maskDumpFake{}, restorer: maskDumpFake{}}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		for _, name := range []string{"app", "app-copy"} {
			if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: name, Engine: store.EnginePostgres, Version: "16"}); err != nil {
				t.Fatal(err)
			}
		}
		saveEmailRule(t, db, "app")
		row := store.DatabaseBranch{ID: "b1", DatabaseName: "app-copy", ParentName: "app", RootName: "app", Mode: dbbranch.ModeAnonymized, Source: "live", ClonePath: "dump", State: dbbranch.StateRequested, RulesetID: "rs1", RulesetVersion: 1, CreatedAt: "t", UpdatedAt: "t"}
		if err := db.CreateDatabaseBranch(ctx, row); err != nil {
			t.Fatal(err)
		}
		removed := false
		c := &dbbranch.Cloner{Store: db, Dumper: maskDumpFake{}, Restorer: maskDumpFake{}, Mask: rt.maskBranchCopy, Rebuild: rt.rebuildMaskedCopy,
			WaitReady: func(context.Context, string) error { return nil },
			Cleanup:   func(context.Context, string) error { removed = true; return nil },
			Container: databaseContainerName}
		err := c.Run(ctx, row, store.EnginePostgres)
		got, gerr := db.GetDatabaseBranch(context.Background(), "app-copy")
		if gerr != nil {
			t.Fatal(gerr)
		}
		for _, target := range ex.targets {
			if target != "db-app-copy" {
				t.Fatalf("masking touched %q", target)
			}
		}
		if tc.stale {
			if err == nil || got.State != dbbranch.StateFailed || !removed || !strings.Contains(got.StateReason, "fresh cluster") {
				t.Fatalf("stale cluster: err %v row %+v", err, got)
			}
			continue
		}
		if fail {
			if err == nil || got.State != dbbranch.StateFailed || !removed || strings.Contains(got.StateReason, "real@person") || !strings.Contains(got.StateReason, "copy was removed") {
				t.Fatalf("failed run: err %v row %+v removed %v", err, got, removed)
			}
			continue
		}
		if err != nil || got.State != dbbranch.StateReady || got.StateReason != "masked public.users.email (fake_email, 3 rows)" {
			t.Fatalf("run: err %v row %+v", err, got)
		}
	}
}
