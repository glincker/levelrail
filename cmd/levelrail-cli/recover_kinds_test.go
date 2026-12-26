package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRecoverRerunsServerMailAndComposeBackups(t *testing.T) {
	at := time.Date(2026, 5, 4, 9, 0, 0, 0, time.UTC)
	items := map[string][]apiclient.RecoveryItem{
		recoverBackup: {{Kind: recoverBackup, ID: "bkp_c", App: "shop", Service: "db", TargetID: "tgt", Name: "shop/db", FailedAt: at, CanRerun: true}},
		recoverControlPlane: {
			{Kind: recoverControlPlane, ID: recoverLocalSnapshotID, Name: "local snapshot", FailedAt: at, CanRerun: true},
			{Kind: recoverControlPlane, ID: recoverOffboxID, Name: "off-box backup", FailedAt: at, CanRerun: true},
		},
		recoverMail: {{Kind: recoverMail, ID: "mail", App: "mail", Name: "mail", FailedAt: at, CanRerun: true}},
	}
	var mu sync.Mutex
	var posts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method == http.MethodPost {
			posts = append(posts, strings.TrimPrefix(r.URL.Path, "/api/v1/"))
			_, _ = w.Write([]byte("{}"))
			return
		}
		res := apiclient.Recovery{Since: at.Add(-time.Hour), Until: at.Add(time.Hour)}
		for _, kind := range recoverKinds {
			res.Kinds = append(res.Kinds, apiclient.RecoveryKind{Kind: kind, State: "ok", Items: items[kind]})
		}
		_ = json.NewEncoder(w).Encode(res)
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	args := []string{"recover", "--yes", "--json", "--api-url", srv.URL}
	if got := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); got != exitOK {
		t.Fatalf("exit = %d (stdout=%q stderr=%q)", got, stdout.String(), stderr.String())
	}
	want := []string{"apps/shop/compose-db-services/db/backups", "system/backups", "system/control-plane-dr/run", "mail/backups"}
	if !slices.Equal(posts, want) {
		t.Errorf("sent = %v, want %v", posts, want)
	}
}
