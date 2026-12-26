package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func keepServer(t *testing.T, current string, sent *map[string]any) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(current))
			return
		}
		_ = json.NewDecoder(r.Body).Decode(sent)
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRun_AppsDatabaseSetKeepsAttachment(t *testing.T) {
	var sent map[string]any
	srv := keepServer(t, `{"name":"web","database_attachment":{"database_name":"old","env_var":"PG_URL","field":"host"}}`, &sent)
	runCLIExpectOK(t, []string{"apps", "database", "set", "web", "--database-name", "main", "--api-url", srv.URL})
	if sent["database_name"] != "main" || sent["env_var"] != "PG_URL" || sent["field"] != "host" {
		t.Errorf("sent = %v, want the current env_var and field kept", sent)
	}
}

func TestRun_DatabasesPublicAccessSetKeepsPortAndBind(t *testing.T) {
	var sent map[string]any
	srv := keepServer(t, `{"name":"db","publicly_accessible":true,"public_port":20007,"public_bind_address":"public"}`, &sent)
	runCLIExpectOK(t, []string{"databases", "public-access", "set", "db", "--api-url", srv.URL})
	if sent["port"] != float64(20007) || sent["bind_address"] != "public" {
		t.Errorf("sent = %v, want the current port and bind address kept", sent)
	}
}
