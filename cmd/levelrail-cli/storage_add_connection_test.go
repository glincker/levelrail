package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_StorageAddUsesSavedConnection(t *testing.T) {
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"bt_1","name":"n","preset":"aws"}`))
	}))
	t.Cleanup(srv.Close)
	runCLIExpectOK(t, []string{"storage", "destinations", "add", "--name", "n", "--provider", "aws", "--bucket", "b", "--use-connection", "cloudaccount:1", "--api-url", srv.URL})
	if !strings.Contains(body, `"use_connection":"cloudaccount:1"`) {
		t.Errorf("body = %s", body)
	}
	if strings.Contains(body, "access_key") {
		t.Errorf("body carries a key field: %s", body)
	}
}

func TestRun_StorageAddRefusesConnectionWithKeys(t *testing.T) {
	for _, extra := range [][]string{{"--access-key-id", "a"}, {"--secret-access-key", "s"}, {"--node", "n1"}} {
		args := append([]string{"storage", "add", "--name", "n", "--bucket", "b", "--use-connection", "cloudaccount:1"}, extra...)
		var stdout, stderr bytes.Buffer
		if got := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); got == exitOK {
			t.Errorf("%v: exit = %d, want a refusal", extra, got)
		}
	}
}
