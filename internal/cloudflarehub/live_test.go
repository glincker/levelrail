package cloudflarehub

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func liveToken(t *testing.T) string {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home dir")
	}
	b, err := os.ReadFile(filepath.Join(home, ".config", "levelrail-secrets", "cloudflare-dns-token.txt")) //nolint:gosec // fixed opt-in path
	if err != nil {
		t.Skip("no live token file")
	}
	return strings.TrimSpace(string(b))
}

// TestLiveInspect runs the read-only inspector against Cloudflare. It logs only counts and booleans.
func TestLiveInspect(t *testing.T) {
	if os.Getenv("LEVELRAIL_LIVE_CF") != "1" {
		t.Skip("set LEVELRAIL_LIVE_CF=1 to run")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	chk, err := NewInspector().Inspect(ctx, liveToken(t))
	if err != nil {
		t.Fatalf("inspect failed: %v", err)
	}
	t.Logf("valid=%v type=%s permissions_readable=%v groups=%d has_expiry=%v", chk.Valid, chk.TokenType, chk.PermissionsReadable, len(chk.PermissionGroups), chk.ExpiresAt != nil)
	for _, f := range chk.Features {
		t.Logf("feature=%s enabled=%v evidence=%s", f.Feature, f.Enabled, f.Evidence)
	}
}

// TestLiveWriteProof creates one throwaway TXT record, reads it back and deletes it.
// It only touches the record it created and logs booleans, never the token or zone.
func TestLiveWriteProof(t *testing.T) {
	if os.Getenv("LEVELRAIL_LIVE_CF") != "1" || os.Getenv("LEVELRAIL_LIVE_CF_WRITE") != "1" {
		t.Skip("set LEVELRAIL_LIVE_CF=1 and LEVELRAIL_LIVE_CF_WRITE=1 to run")
	}
	token := liveToken(t)
	home, _ := os.UserHomeDir()
	zb, err := os.ReadFile(filepath.Join(home, ".config", "levelrail-secrets", "cloudflare-test-zone.txt")) //nolint:gosec // fixed opt-in path
	if err != nil {
		t.Skip("no live zone file")
	}
	zone := strings.TrimSpace(string(zb))
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	client := &http.Client{Timeout: 20 * time.Second}
	call := func(method, path string, body any) (int, liveEnvelope) {
		var rdr *bytes.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		} else {
			rdr = bytes.NewReader(nil)
		}
		req, err := http.NewRequestWithContext(ctx, method, BaseURL+path, rdr)
		if err != nil {
			t.Fatalf("build request failed")
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		res, err := client.Do(req)
		if err != nil {
			return 0, liveEnvelope{}
		}
		defer func() { _ = res.Body.Close() }()
		var env liveEnvelope
		_ = json.NewDecoder(res.Body).Decode(&env)
		return res.StatusCode, env
	}

	code, env := call(http.MethodGet, "/zones?name="+url.QueryEscape(zone), nil)
	var zones []struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(env.Result, &zones)
	if code != http.StatusOK || len(zones) != 1 {
		t.Fatalf("zone lookup failed: status=%d matches=%d", code, len(zones))
	}
	zid := zones[0].ID

	suffix := make([]byte, 6)
	_, _ = rand.Read(suffix)
	name := "_levelrail-validate-" + hex.EncodeToString(suffix) + "." + zone
	value := "levelrail-write-proof-" + hex.EncodeToString(suffix)

	code, env = call(http.MethodPost, "/zones/"+zid+"/dns_records", map[string]any{"type": "TXT", "name": name, "content": value, "ttl": 60})
	var created struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(env.Result, &created)
	createdOK := code == http.StatusOK && created.ID != ""
	deleted := false
	if created.ID != "" {
		// Cleanup runs even when a later step fails; it deletes only the id created above.
		t.Cleanup(func() {
			if !deleted {
				c, _ := call(http.MethodDelete, "/zones/"+zid+"/dns_records/"+created.ID, nil)
				t.Logf("cleanup_delete_status=%d", c)
			}
		})
	}
	if !createdOK {
		t.Fatalf("created=false status=%d", code)
	}

	code, env = call(http.MethodGet, "/zones/"+zid+"/dns_records/"+created.ID, nil)
	var got struct {
		Content string `json:"content"`
	}
	_ = json.Unmarshal(env.Result, &got)
	readOK := code == http.StatusOK && strings.Trim(got.Content, `"`) == value

	code, _ = call(http.MethodDelete, "/zones/"+zid+"/dns_records/"+created.ID, nil)
	deleted = code == http.StatusOK
	gone, _ := call(http.MethodGet, "/zones/"+zid+"/dns_records/"+created.ID, nil)
	t.Logf("created=%v read=%v deleted=%v gone=%v", createdOK, readOK, deleted, gone == http.StatusNotFound)
	if !readOK || !deleted {
		t.Fatalf("write proof incomplete: read=%v deleted=%v", readOK, deleted)
	}
}

type liveEnvelope struct {
	Success bool            `json:"success"`
	Result  json.RawMessage `json:"result"`
}
