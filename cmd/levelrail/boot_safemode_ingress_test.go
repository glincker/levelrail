package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	ingressdriver "github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/safemode"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// safeModeDataDir holds a master key, an empty database and a snapshot sealed with sealKey
// (the data dir's own key when nil) that answers on the returned URL.
func safeModeDataDir(t *testing.T, sealKey *secrets.MasterKey) (dir, url string) {
	t.Helper()
	dir = t.TempDir()
	t.Setenv("APP_DATA_DIR", dir)
	t.Setenv("APP_MASTER_KEY", "")
	t.Setenv(envMasterKeyFile, "")
	t.Setenv("APP_INGRESS_ADMIN_ADDR", "off")

	mk, _, err := loadOrGenerateMasterKey(dir)
	if err != nil {
		t.Fatal(err)
	}
	if sealKey == nil {
		sealKey = mk
	}
	db, err := store.Open(context.Background(), filepath.Join(dir, storeFilename))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	ref, err := json.Marshal(ingressdriver.NewSQLiteStorageRef())
	if err != nil {
		t.Fatal(err)
	}
	cfg := fmt.Sprintf(`{"storage":%s,"apps":{"http":{"servers":{"s":{"listen":[%q],"automatic_https":{"disable":true},"trusted_proxies":{"source":"static","ranges":["127.0.0.0/8"]},"routes":[{"match":[{"path":["/geo"]}],"handle":[{"handler":"levelrail_geo","rule":{"mode":"deny","countries":["RU"],"action":"block"}}]},{"handle":[{"handler":"static_response","body":"saved route"}]}]}}}}}`, ref, addr)
	snap, err := ingressdriver.NewSnapshotStore(filepath.Join(dir, ingressdriver.SnapshotFilename),
		secrets.NewManager(nil, sealKey).DeriveKey(ingressdriver.SnapshotKeyPurpose))
	if err != nil {
		t.Fatal(err)
	}
	var none *ingressdriver.InheritedSockets
	if err := snap.Save(ingressdriver.SnapshotData{SavedAt: time.Now().UTC(), Fingerprint: none.Fingerprint(), Config: []byte(cfg)}); err != nil {
		t.Fatal(err)
	}
	return dir, "http://" + addr
}

func fetchRoute(url string) (string, error) {
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	res, err := client.Get(url)
	if err != nil {
		return "", err
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	return string(body), err
}

func TestSafeModeServesSavedRoutesWithoutWriting(t *testing.T) {
	dir, url := safeModeDataDir(t, nil)
	files := []string{storeFilename, ingressdriver.SnapshotFilename, masterKeyFilename}
	before := map[string]string{}
	for _, f := range files {
		_, sum, err := store.FileSHA256(filepath.Join(dir, f))
		if err != nil {
			t.Fatal(err)
		}
		before[f] = sum
	}

	status, stop := startSafeModeRoutes(context.Background(), quietBootLogger())
	body, err := fetchRoute(url)
	stop()

	if !status.Serving || status.SavedAt == nil {
		t.Fatalf("status = %+v, want serving with the snapshot time", status)
	}
	if err != nil || body != "saved route" {
		t.Fatalf("saved route answered %q, %v", body, err)
	}
	if _, err := fetchRoute(url); err == nil {
		t.Fatal("the proxy must stop when safe mode ends")
	}
	for _, f := range files {
		if _, sum, err := store.FileSHA256(filepath.Join(dir, f)); err != nil || sum != before[f] {
			t.Errorf("%s changed in safe mode (%v)", f, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, safeModeRoutesMarker)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a clean stop must remove the attempt marker, stat: %v", err)
	}
}

func TestSafeModeServesNothingItShouldNot(t *testing.T) {
	foreign, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		sealKey *secrets.MasterKey
		setup   func(t *testing.T, dir string)
	}{
		"disabled by env":         {setup: func(t *testing.T, _ string) { t.Setenv(envSafeModeServeRoutes, "false") }},
		"sealed with another key": {sealKey: foreign},
		"master key missing": {setup: func(t *testing.T, dir string) {
			if err := os.Remove(filepath.Join(dir, masterKeyFilename)); err != nil {
				t.Fatal(err)
			}
		}},
		"attempts used up":  {setup: func(t *testing.T, dir string) { writeAttempts(t, dir, "3") }},
		"unreadable marker": {setup: func(t *testing.T, dir string) { writeAttempts(t, dir, "x") }},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			dir, url := safeModeDataDir(t, tc.sealKey)
			if tc.setup != nil {
				tc.setup(t, dir)
			}
			status, stop := startSafeModeRoutes(context.Background(), quietBootLogger())
			defer stop()
			if status.Serving {
				t.Fatalf("status = %+v, want not serving", status)
			}
			if body, err := fetchRoute(url); err == nil {
				t.Fatalf("served %q", body)
			}
			if name == "master key missing" {
				if _, err := os.Stat(filepath.Join(dir, masterKeyFilename)); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("safe mode must never create a master key, stat: %v", err)
				}
			}
		})
	}
}

func writeAttempts(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, safeModeRoutesMarker), []byte(content), 0o600); err != nil { //nolint:gosec // path under t.TempDir
		t.Fatal(err)
	}
}

func TestSafeModeRoutesRetryAfterUncleanEnd(t *testing.T) {
	dir, url := safeModeDataDir(t, nil)
	t.Setenv(envSafeModeRouteAttempts, "2")
	// A marker from an earlier version is empty and counts as one run.
	writeAttempts(t, dir, "")

	status, stop := startSafeModeRoutes(context.Background(), quietBootLogger())
	body, err := fetchRoute(url)
	running, readErr := os.ReadFile(filepath.Join(dir, safeModeRoutesMarker)) //nolint:gosec // path under t.TempDir
	stop()
	if !status.Serving || err != nil || body != "saved route" {
		t.Fatalf("after one unclean end: status=%+v body=%q err=%v", status, body, err)
	}
	if readErr != nil || string(running) != "2" {
		t.Fatalf("marker while serving = %q, %v, want 2", running, readErr)
	}

	// The process was killed while serving: the count it wrote stays behind.
	writeAttempts(t, dir, string(running))
	status, stop = startSafeModeRoutes(context.Background(), quietBootLogger())
	stop()
	if status.Serving || !strings.Contains(status.Note, safeModeRoutesMarker) {
		t.Fatalf("attempts used up: status = %+v, want off and the marker named", status)
	}

	markBootHealthy(safemode.NewLedger(dir), quietBootLogger(), dir)
	status, stop = startSafeModeRoutes(context.Background(), quietBootLogger())
	stop()
	if !status.Serving {
		t.Fatalf("after a healthy boot: status = %+v, want serving", status)
	}
}

func TestSafeModeCountryRuleWithoutSource(t *testing.T) {
	t.Setenv(ingressdriver.EnvGeoIPDB, "")
	_, url := safeModeDataDir(t, nil)
	status, stop := startSafeModeRoutes(context.Background(), quietBootLogger())
	defer stop()
	if !status.Serving {
		t.Fatalf("status = %+v, want serving", status)
	}
	req, err := http.NewRequest(http.MethodGet, url+"/geo", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	res, err := (&http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("country ruled route answered %d, want 503", res.StatusCode)
	}
}
