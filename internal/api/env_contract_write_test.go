package api

import (
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/glincker/levelrail/internal/failure"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

var envContractModes sync.Map // *Router to *atomic.Value

// Background build hooks read rt.runtimeSettings, so swap it once and change only the value.
func setEnvContractMode(rt *Router, db *store.DB, mode string) {
	v, installed := envContractModes.LoadOrStore(rt, &atomic.Value{})
	cur := v.(*atomic.Value)
	cur.Store(mode)
	if installed {
		return
	}
	rt.runtimeSettings = runtimesettings.New(db, func(k string) (string, bool) {
		if k != "APP_ENV_CONTRACT_MODE" {
			return "", false
		}
		s, ok := cur.Load().(string)
		return s, ok
	})
}

func requireEnvKey(t *testing.T, db *store.DB, keys ...string) {
	t.Helper()
	rules := make([]store.EnvContractRule, 0, len(keys))
	for _, k := range keys {
		rules = append(rules, store.EnvContractRule{Key: k, Required: true})
	}
	if err := db.ReplaceEnvContract(t.Context(), "web", rules); err != nil {
		t.Fatal(err)
	}
}

func assertBlocked(t *testing.T, rec interface{ String() string }, key string) {
	t.Helper()
	body := rec.String()
	if !strings.Contains(body, `"code":"`+failure.CodeEnvContractBlocked+`"`) || !strings.Contains(body, key) {
		t.Fatalf("body = %s", body)
	}
}

func TestEnvContractWrite_PutEnvBlockAndWarn(t *testing.T) {
	f := newEnvFixture(t)
	requireEnvKey(t, f.db, "PORT")
	const path = "/api/v1/apps/web/env"

	setEnvContractMode(f.rt, f.db, "block")
	rec := f.do(t, f.cookie, http.MethodPut, path, `{"unset":["PORT"]}`, http.StatusConflict)
	assertBlocked(t, rec.Body, "PORT")
	rec = f.do(t, f.cookie, http.MethodPut, path, `{"set":{"PORT":""}}`, http.StatusConflict)
	assertBlocked(t, rec.Body, "PORT")
	svc, _ := f.db.GetDesiredService(t.Context(), "web")
	if svc.Env["PORT"] != "3000" {
		t.Fatalf("blocked write changed env: %v", svc.Env)
	}
	f.do(t, f.cookie, http.MethodPut, path, `{"set":{"UNRELATED":"1"},"unset":["QUARTER_V1"]}`, http.StatusOK)

	setEnvContractMode(f.rt, f.db, "warn")
	rec = f.do(t, f.cookie, http.MethodPut, path, `{"unset":["PORT"]}`, http.StatusOK)
	if rec.Header().Get(envContractWarningHeader) != "PORT" {
		t.Fatalf("warning header = %q", rec.Header().Get(envContractWarningHeader))
	}
}

func TestEnvContractWrite_ApplyBlocksRemovalOnly(t *testing.T) {
	f := newEnvFixture(t)
	requireEnvKey(t, f.db, "PORT")
	setEnvContractMode(f.rt, f.db, "block")
	const path = "/api/v1/apps/web/env/apply"

	f.do(t, f.cookie, http.MethodPost, path, `{"set":{"OTHER_KEY":"1"}}`, http.StatusOK)
	rec := f.do(t, f.cookie, http.MethodPost, path, `{"unset":["PORT"]}`, http.StatusConflict)
	assertBlocked(t, rec.Body, "PORT")
	f.do(t, f.cookie, http.MethodPost, path, `{"dry_run":true,"unset":["PORT"]}`, http.StatusConflict)

	setEnvContractMode(f.rt, f.db, "warn")
	rec = f.do(t, f.cookie, http.MethodPost, path, `{"unset":["PORT"]}`, http.StatusOK)
	if rec.Header().Get(envContractWarningHeader) != "PORT" {
		t.Fatalf("warning header = %q", rec.Header().Get(envContractWarningHeader))
	}
}

func TestEnvContractWrite_RestoreBlockAndWarn(t *testing.T) {
	f := newEnvFixture(t)
	f.do(t, f.cookie, http.MethodPut, "/api/v1/apps/web", `{"name":"web","image":"img:v1","port":3000,"env":{"PORT":"3000"}}`, http.StatusOK)
	f.do(t, f.cookie, http.MethodPut, "/api/v1/apps/web", `{"name":"web","image":"img:v1","port":3000,"env":{"PORT":"3000","NEEDED":"x"}}`, http.StatusOK)
	requireEnvKey(t, f.db, "NEEDED")
	const path = "/api/v1/apps/web/env/revisions/1/restore"

	setEnvContractMode(f.rt, f.db, "block")
	rec := f.do(t, f.cookie, http.MethodPost, path, `{"confirm":"web"}`, http.StatusConflict)
	assertBlocked(t, rec.Body, "NEEDED")
	svc, _ := f.db.GetDesiredService(t.Context(), "web")
	if svc.Env["NEEDED"] != "x" {
		t.Fatalf("blocked restore changed env: %v", svc.Env)
	}

	setEnvContractMode(f.rt, f.db, "warn")
	rec = f.do(t, f.cookie, http.MethodPost, path, `{"confirm":"web"}`, http.StatusOK)
	if rec.Header().Get(envContractWarningHeader) != "NEEDED" {
		t.Fatalf("warning header = %q", rec.Header().Get(envContractWarningHeader))
	}
}

func TestEnvContractWrite_RollbackBlockAndWarn(t *testing.T) {
	rt, db, cookie := newSafetyRouter(t, inspectResolver{})
	svc, _ := db.GetDesiredService(t.Context(), "web")
	svc.Env = map[string]string{"PORT": "80", "NEEDED": "x"}
	if err := db.SaveDesiredService(t.Context(), *svc); err != nil {
		t.Fatal(err)
	}
	requireEnvKey(t, db, "NEEDED")
	seedTarget(t, db, store.DeployAttempt{
		ID: "dep_old", Image: "nginx:1", ImageDigest: "sha256:aaa", DigestReason: store.DigestReasonResolved,
		Snapshot: store.DeployAttemptSnapshot{Env: []store.DeployAttemptEnvKey{{Key: "PORT", Kind: store.DeployAttemptEnvKindLiteral, Value: "80"}}},
	})

	setEnvContractMode(rt, db, "block")
	rec := rollbackTo(rt, cookie, t, "dep_old", "")
	if rec.Code != http.StatusConflict {
		t.Fatalf("block rollback = %d %s", rec.Code, rec.Body.String())
	}
	assertBlocked(t, rec.Body, "NEEDED")
	if rec := rollbackTo(rt, cookie, t, "dep_old", ""); rec.Code != http.StatusConflict {
		t.Fatalf("repeat = %d", rec.Code)
	}

	setEnvContractMode(rt, db, "warn")
	rec = rollbackTo(rt, cookie, t, "dep_old", "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("warn rollback = %d %s", rec.Code, rec.Body.String())
	}
}
