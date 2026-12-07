package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestSetEnvironmentDefaultsRequest_ApplyTo(t *testing.T) {
	mem, req, cpu, bad := int64(256), int64(512), 0.5, -1.0
	cur := store.EnvironmentDefaults{EnvironmentID: "e", NanoCPUs: 2e9}

	got, err := setEnvironmentDefaultsRequest{MemoryMB: &mem, CPU: &cpu}.applyTo(cur)
	if err != nil || got.MemoryBytes != 256*bytesPerMB || got.NanoCPUs != 5e8 {
		t.Fatalf("merge = %+v, %v; omitted fields must be kept", got, err)
	}
	if _, err := (setEnvironmentDefaultsRequest{MemoryMB: &mem, RequestMemoryMB: &req}).applyTo(cur); err == nil {
		t.Error("a request above the limit must be refused")
	}
	if _, err := (setEnvironmentDefaultsRequest{CPU: &bad}).applyTo(cur); err == nil {
		t.Error("negative cpu must be refused")
	}
	huge := 1e12
	if _, err := (setEnvironmentDefaultsRequest{CPU: &huge}).applyTo(cur); err == nil {
		t.Error("a cpu above the cap must be refused")
	}
}

func TestEnvironmentDefaults_InheritExplicitWinsAndCeilingRefuses(t *testing.T) {
	rt, db, cookie, proj := quotaFixture(t)
	ctx := context.Background()
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_d", ProjectID: proj, Name: "staging", CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if code, body := quotaDo(t, rt, cookie, http.MethodPut, "/api/v1/environments/env_d/defaults", `{"memory_mb":512,"request_memory_mb":600}`); code != http.StatusBadRequest {
		t.Fatalf("request above limit = %d %s, want 400", code, body)
	}
	if code, body := quotaDo(t, rt, cookie, http.MethodPut, "/api/v1/environments/env_d/defaults", `{"memory_mb":512,"cpu":1}`); code != http.StatusOK {
		t.Fatalf("set defaults = %d %s", code, body)
	}

	if code, body := createQuotaApp(t, rt, cookie, "inherit", proj, `,"environment_id":"env_d"`); code != http.StatusCreated {
		t.Fatalf("create = %d %s", code, body)
	}
	svc, err := db.GetDesiredService(ctx, "inherit")
	if err != nil || svc.Resources == nil || svc.Resources.MemoryBytes != 512*bytesPerMB || svc.Resources.NanoCPUs != nanoCPUsPerCore {
		t.Fatalf("inherited resources = %+v, %v", svc.Resources, err)
	}

	if code, body := createQuotaApp(t, rt, cookie, "explicit", proj, `,"environment_id":"env_d","resources":{"memory_bytes":134217728}`); code != http.StatusCreated {
		t.Fatalf("create = %d %s", code, body)
	}
	svc, _ = db.GetDesiredService(ctx, "explicit")
	if svc.Resources.MemoryBytes != 128*bytesPerMB || svc.Resources.NanoCPUs != nanoCPUsPerCore {
		t.Fatalf("explicit memory must win and CPU still inherit: %+v", svc.Resources)
	}

	for _, n := range []string{"inherit", "explicit"} {
		if err := db.SetServiceEnvironment(ctx, n, "env_d"); err != nil {
			t.Fatal(err)
		}
	}
	if code, body := quotaDo(t, rt, cookie, http.MethodPut, "/api/v1/environments/env_d/quota", `{"max_memory_mb":700}`); code != http.StatusOK {
		t.Fatalf("set quota = %d %s", code, body)
	}
	code, body := createQuotaApp(t, rt, cookie, "toobig", proj, `,"environment_id":"env_d"`)
	if code != http.StatusConflict || !strings.Contains(body, "quota") {
		t.Fatalf("create past the lower ceiling = %d %s, want 409", code, body)
	}
}

func TestEnvironmentDefaults_ForeignEnvironmentIsIgnoredAndConflictRefused(t *testing.T) {
	rt, db, cookie, proj := quotaFixture(t)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_other", Name: "other", CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_other", ProjectID: "proj_other", Name: "theirs", CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetEnvironmentDefaults(ctx, store.EnvironmentDefaults{EnvironmentID: "env_other", MemoryBytes: 256 * bytesPerMB}); err != nil {
		t.Fatal(err)
	}
	if code, body := createQuotaApp(t, rt, cookie, "foreign", proj, `,"environment_id":"env_other"`); code != http.StatusCreated {
		t.Fatalf("create = %d %s", code, body)
	}
	svc, _ := db.GetDesiredService(ctx, "foreign")
	if svc.Resources != nil && svc.Resources.MemoryBytes != 0 {
		t.Fatalf("another project's environment defaults leaked: %+v", svc.Resources)
	}

	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_own", ProjectID: proj, Name: "own", CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetEnvironmentDefaults(ctx, store.EnvironmentDefaults{EnvironmentID: "env_own", RequestMemoryBytes: 512 * bytesPerMB}); err != nil {
		t.Fatal(err)
	}
	code, body := createQuotaApp(t, rt, cookie, "conflict", proj, `,"environment_id":"env_own","resources":{"memory_bytes":134217728}`)
	if code != http.StatusBadRequest {
		t.Fatalf("default request above an explicit limit = %d %s, want 400", code, body)
	}
}
