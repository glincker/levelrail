package levelrail

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

type clientFixture struct {
	Device struct {
		Start   map[string]any `json:"start"`
		Pending map[string]any `json:"pending"`
		Token   map[string]any `json:"token"`
	} `json:"device"`
	Changes string           `json:"changes"`
	Inbox   []map[string]any `json:"inbox"`
}

func loadClientFixture(t *testing.T) clientFixture {
	t.Helper()
	raw, err := os.ReadFile("../../fixtures/contract.json")
	if err != nil {
		t.Fatal(err)
	}
	var f clientFixture
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestContractDeviceSignIn(t *testing.T) {
	f := loadClientFixture(t)
	polls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/auth/device/start" {
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(f.Device.Start)
			return
		}
		if polls++; polls == 1 {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(f.Device.Pending)
			return
		}
		_ = json.NewEncoder(w).Encode(f.Device.Token)
	}))
	defer srv.Close()
	c, ctx := New(srv.URL, ""), context.Background()

	var start, tok map[string]any
	if _, err := c.Invoke(ctx, "handleDeviceAuthStart", nil, nil, map[string]string{"client_name": "laptop"}, &start); err != nil || start["user_code"] != "ABCD-EFGH" {
		t.Fatalf("start = %v, %v", start, err)
	}
	body := map[string]any{"device_code": start["device_code"]}
	_, err := c.Invoke(ctx, "handleDeviceAuthToken", nil, nil, body, &tok)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Message != "authorization_pending" {
		t.Fatalf("pending = %v", err)
	}
	if _, err := c.Invoke(ctx, "handleDeviceAuthToken", nil, nil, body, &tok); err != nil || tok["token"] != "example-token" {
		t.Fatalf("token = %v, %v", tok, err)
	}
}

func TestContractChangesAndInbox(t *testing.T) {
	f := loadClientFixture(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/inbox" {
			_ = json.NewEncoder(w).Encode(f.Inbox)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, f.Changes)
	}))
	defer srv.Close()
	c, ctx := New(srv.URL, "tok"), context.Background()

	var beats int64
	var topics []string
	for ev, err := range c.Changes(ctx) {
		if err != nil {
			t.Fatal(err)
		}
		if ev.Heartbeat {
			beats = ev.HeartbeatMS
		}
		topics = append(topics, ev.Topics...)
	}
	if beats != 15000 || strings.Join(topics, ",") != "apps,inbox" {
		t.Fatalf("beat = %d topics = %v", beats, topics)
	}

	var items []map[string]any
	if _, err := c.Invoke(ctx, "handleListInbox", nil, nil, nil, &items); err != nil || len(items) != 1 || items[0]["id"] != "ah_contract1" {
		t.Fatalf("inbox = %v, %v", items, err)
	}
}
