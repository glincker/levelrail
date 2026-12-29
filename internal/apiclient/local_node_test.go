package apiclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWithLocalNodeAddsTheControlPlaneOnce(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode([]DeployTargetGroup{{Kind: "local", Nodes: []DeployTargetNode{{Name: "local", Status: "online", IsLocal: true}}}})
	}))
	defer srv.Close()
	client := NewClient(srv.URL, "test-token")

	got := client.WithLocalNode(context.Background(), nil)
	if len(got) != 1 || got[0].ID != LocalNodeID || !got[0].IsLocal {
		t.Fatalf("nodes = %+v, want the control plane server", got)
	}
	if again := client.WithLocalNode(context.Background(), got); len(again) != 1 {
		t.Errorf("nodes = %+v, want no duplicate", again)
	}
}
