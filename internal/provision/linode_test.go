package provision

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const linodeTestToken = "linode-test-token-123" //nolint:gosec // fake test token

func newTestLinode(t *testing.T, handler http.HandlerFunc) *Linode {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	c := newHTTPClient(srv.URL, linodeTestToken)
	c.sleep = func(context.Context, time.Duration) error { return nil }
	return &Linode{client: c, token: linodeTestToken}
}

func linodeJSON(w http.ResponseWriter, v any) { _ = json.NewEncoder(w).Encode(v) }

func TestLinode_ListRegionsAndSizes_FollowPagesAndPrice(t *testing.T) {
	l := newTestLinode(t, func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page")
		switch r.URL.Path {
		case "/regions":
			id := map[string]string{"1": "us-east", "2": "eu-west"}[page]
			data := []map[string]any{{"id": id, "label": "L-" + id, "capabilities": []string{"Linodes", "Metadata"}}}
			if page == "2" {
				data = append(data, map[string]any{"id": "no-meta", "label": "X", "capabilities": []string{"Linodes"}})
			}
			linodeJSON(w, map[string]any{"data": data, "page": map[string]int{"1": 1, "2": 2}[page], "pages": 2})
		case "/linode/types":
			linodeJSON(w, map[string]any{"data": []map[string]any{
				{"id": "g6-nanode-1", "label": "Nanode 1GB", "memory": 1024, "disk": 25600, "vcpus": 1, "price": map[string]any{"monthly": 5},
					"region_prices": []map[string]any{{"id": "id-cgk", "monthly": 6.5}}},
				{"id": "g6-noprice", "label": "NoPrice", "price": map[string]any{}},
			}, "page": 1, "pages": 1})
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	})
	regions, err := l.ListRegions(context.Background())
	if err != nil || len(regions) != 2 || regions[1].ID != "eu-west" {
		t.Fatalf("regions=%v err=%v", regions, err)
	}
	sizes, err := l.ListSizes(context.Background(), "")
	if err != nil || len(sizes) != 2 {
		t.Fatalf("sizes=%v err=%v", sizes, err)
	}
	if s := sizes[0]; s.PriceMonthly != "5.00" || s.Currency != "USD" || s.Disk != 25 || s.Memory != 1024 {
		t.Errorf("size = %+v", s)
	}
	if sizes[1].PriceMonthly != "" {
		t.Errorf("unknown price should be empty, got %q", sizes[1].PriceMonthly)
	}
	regional, err := l.ListSizes(context.Background(), "id-cgk")
	if err != nil || regional[0].PriceMonthly != "6.50" {
		t.Errorf("regional price = %v err=%v", regional, err)
	}
}

func TestLinode_CreateServer_SendsTagUserDataAndHidesRootPass(t *testing.T) {
	var got map[string]any
	l := newTestLinode(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/regions/us-east":
			linodeJSON(w, map[string]any{"id": "us-east", "capabilities": []string{"Linodes", "Metadata"}})
		case r.Method == http.MethodGet:
			linodeJSON(w, map[string]any{"data": []any{}, "page": 1, "pages": 1})
		case r.Method == http.MethodPost:
			_ = json.NewDecoder(r.Body).Decode(&got)
			linodeJSON(w, map[string]any{"id": 4242, "ipv4": []string{"192.168.1.5", "203.0.113.9"}})
		}
	})
	id, ip, err := l.CreateServer(context.Background(), CreateOpts{
		Region: "us-east", Size: "g6-nanode-1", Name: "web 1!", UserData: "#cloud-config\nx: 1", ProvisionID: "npv_1",
	})
	if err != nil || id != "4242" || ip != "203.0.113.9" {
		t.Fatalf("id=%q ip=%q err=%v", id, ip, err)
	}
	pass, _ := got["root_pass"].(string)
	if pass == "" || strings.Contains(id+ip, pass) {
		t.Errorf("root_pass empty or leaked")
	}
	md, _ := got["metadata"].(map[string]any)
	ud, _ := md["user_data"].(string)
	if dec, _ := base64.StdEncoding.DecodeString(ud); string(dec) != "#cloud-config\nx: 1" {
		t.Errorf("user_data = %q", ud)
	}
	if !strings.Contains(strings.Join(anyStrings(got["tags"]), ","), "lr-prov-npv_1") || got["booted"] != true {
		t.Errorf("tags/booted = %v %v", got["tags"], got["booted"])
	}
	if lbl := got["label"]; lbl != "web-1-npv_1" {
		t.Errorf("label = %v", lbl)
	}
}

func anyStrings(v any) []string {
	var out []string
	items, _ := v.([]any)
	for _, i := range items {
		if s, ok := i.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func TestLinode_CreateServer_RetryReturnsExistingWithoutSecondPost(t *testing.T) {
	var posts atomic.Int32
	l := newTestLinode(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posts.Add(1)
		}
		if r.Header.Get("X-Filter") == "" && r.Method == http.MethodGet {
			t.Errorf("missing tag filter")
		}
		linodeJSON(w, map[string]any{"data": []map[string]any{
			{"id": 77, "ipv4": []string{"203.0.113.7"}, "tags": []string{"levelrail", "lr-prov-npv_1"}},
		}})
	})
	id, ip, err := l.CreateServer(context.Background(), CreateOpts{Region: "us-east", Size: "x", Name: "n", ProvisionID: "npv_1"})
	if err != nil || id != "77" || ip != "203.0.113.7" || posts.Load() != 0 {
		t.Fatalf("id=%q ip=%q err=%v posts=%d", id, ip, err, posts.Load())
	}
}

func TestLinode_StatusMapping(t *testing.T) {
	cases := map[string]ServerStatus{
		"provisioning": ServerStatusPending, "booting": ServerStatusPending, "rebooting": ServerStatusPending,
		"migrating": ServerStatusPending, "cloning": ServerStatusPending, "restoring": ServerStatusPending,
		"running": ServerStatusRunning, "offline": ServerStatusError, "stopped": ServerStatusError,
		"deleting": ServerStatusError, "weird": ServerStatusError,
	}
	for in, want := range cases {
		if got := linodeStatus(in, "203.0.113.1"); got != want {
			t.Errorf("%s: got %s want %s", in, got, want)
		}
	}
	if linodeStatus("running", "") != ServerStatusPending {
		t.Errorf("running without an ip should stay pending")
	}
}

func TestLinode_Delete_NotFoundIsSuccessAndBadIDNeverCalls(t *testing.T) {
	var calls atomic.Int32
	l := newTestLinode(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusNotFound)
	})
	if err := l.DeleteServer(context.Background(), "123"); err != nil {
		t.Errorf("404 delete: %v", err)
	}
	before := calls.Load()
	if err := l.DeleteServer(context.Background(), "../account"); err == nil || calls.Load() != before {
		t.Errorf("bad id should fail without a call: err=%v", err)
	}
}

func TestLinode_ErrorsNeverContainTokenOrBody(t *testing.T) {
	l := newTestLinode(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errors":[{"reason":"bad ` + linodeTestToken + `"}]}`))
	})
	_, err := l.ListRegions(context.Background())
	if err == nil || strings.Contains(err.Error(), linodeTestToken) || strings.Contains(err.Error(), "reason") {
		t.Fatalf("err = %v", err)
	}
	_, _, err = l.CreateServer(context.Background(), CreateOpts{Region: "r", Size: "s", Name: "n"})
	if err == nil || strings.Contains(err.Error(), linodeTestToken) {
		t.Fatalf("create err = %v", err)
	}
}

func TestLinode_Capabilities_ReadGrantedAndScopeProvesWrite(t *testing.T) {
	l := newTestLinode(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/profile" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("X-OAuth-Scopes", "linodes:read_write")
		linodeJSON(w, map[string]any{})
	})
	caps := l.ProbeCapabilities(context.Background(), 2)
	state := map[string]string{}
	for _, c := range caps.Capabilities {
		state[c.ID] = c.State
	}
	if state["account.read"] != CapabilityMissing || state["instances.read"] != CapabilityGranted || state["instances.create"] != CapabilityGranted {
		t.Errorf("states = %v", state)
	}
}

func TestLinodeLabel_LongNameKeepsProvisionSuffixAndMinLength(t *testing.T) {
	got := linodeLabel(strings.Repeat("a", 100), "npv_abc123")
	if len(got) != 64 || !strings.HasSuffix(got, "-npv_abc123") {
		t.Errorf("label = %q (%d)", got, len(got))
	}
	if got := linodeLabel("x", ""); len(got) < 3 {
		t.Errorf("short label = %q", got)
	}
}

func TestLinode_CreateServer_RefusesRegionWithoutMetadata(t *testing.T) {
	var posted atomic.Bool
	l := newTestLinode(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/regions/ap-old":
			linodeJSON(w, map[string]any{"id": "ap-old", "capabilities": []string{"Linodes"}})
		case r.Method == http.MethodPost:
			posted.Store(true)
		default:
			linodeJSON(w, map[string]any{"data": []any{}, "page": 1, "pages": 1})
		}
	})
	_, _, err := l.CreateServer(context.Background(), CreateOpts{Region: "ap-old", Size: "g6-nanode-1", Name: "web"})
	if err == nil || !strings.Contains(err.Error(), "does not support cloud-init metadata") || posted.Load() {
		t.Fatalf("err=%v posted=%v", err, posted.Load())
	}
}

func TestLinodeLabel_EmptyFallsBackToDefault(t *testing.T) {
	if got := linodeLabel("!!", ""); got != "lr-node" {
		t.Errorf("label = %q", got)
	}
}

func TestLinodeTag_LongIDsSharingAPrefixStayDistinctAndWithinLimit(t *testing.T) {
	prefix := strings.Repeat("a", 60)
	a, b := linodeTag(prefix+"-one"), linodeTag(prefix+"-two")
	if a == b {
		t.Fatalf("tags collide: %q", a)
	}
	if len(a) > linodeMaxTag || len(b) > linodeMaxTag {
		t.Fatalf("tag over %d chars: %q %q", linodeMaxTag, a, b)
	}
	if got := linodeTag("short-id"); got != "lr-prov-short-id" {
		t.Fatalf("short ids stay readable: %q", got)
	}
}
