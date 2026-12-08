package levelrail

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
)

type contractFixture struct {
	Error struct {
		Status int            `json:"status"`
		Body   map[string]any `json:"body"`
	} `json:"error"`
	Pages []struct {
		Items      []map[string]any `json:"items"`
		NextCursor string           `json:"next_cursor"`
	} `json:"pages"`
	IdempotencyKey string `json:"idempotency_key"`
}

func loadContract(t *testing.T) contractFixture {
	t.Helper()
	raw, err := os.ReadFile("../../fixtures/contract.json")
	if err != nil {
		t.Fatal(err)
	}
	var f contractFixture
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestContractTypedError(t *testing.T) {
	f := loadContract(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(f.Error.Status)
		_ = json.NewEncoder(w).Encode(f.Error.Body)
	}))
	defer srv.Close()
	_, err := New(srv.URL, "tok").GetApp(context.Background(), "web")
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %v, want *APIError", err)
	}
	if apiErr.Status != f.Error.Status || apiErr.Code != "app_name_taken" || apiErr.FixID != "fix.rename_app" || apiErr.RequestID != "req-contract-1" {
		t.Fatalf("decoded = %+v", apiErr)
	}
}

func TestContractPagination(t *testing.T) {
	f := loadContract(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i := 0
		if r.URL.Query().Get("cursor") == f.Pages[0].NextCursor {
			i = 1
		}
		if f.Pages[i].NextCursor != "" {
			w.Header().Set(nextCursorHeader, f.Pages[i].NextCursor)
		}
		_ = json.NewEncoder(w).Encode(f.Pages[i].Items)
	}))
	defer srv.Close()
	var names []string
	for app, err := range New(srv.URL, "tok").AllApps(context.Background(), ListOptions{Limit: 2}) {
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, app["name"].(string))
	}
	if strings.Join(names, ",") != "a,b,c" {
		t.Fatalf("names = %v", names)
	}
}

// A caller retry must carry the same key; the SDK does not retry on its own.
func TestContractIdempotencyKeyReplay(t *testing.T) {
	f := loadContract(t)
	var mu sync.Mutex
	var keys []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"name":"web"}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "tok")
	ctx := WithIdempotencyKey(context.Background(), f.IdempotencyKey)
	for range 2 {
		if _, err := c.Invoke(ctx, "handleCreateApp", nil, nil, map[string]string{"name": "web"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if len(keys) != 2 || keys[0] != f.IdempotencyKey || keys[1] != f.IdempotencyKey {
		t.Fatalf("keys = %v", keys)
	}
}

func TestContractRetryAfter429(t *testing.T) {
	t.Skip("the Go SDK does not retry 429 responses; the caller owns the retry loop")
}
