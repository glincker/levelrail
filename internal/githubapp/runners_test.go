package githubapp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestJITRunner_GenerateAndDelete(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &got)
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"runner":{"id":7},"encoded_jit_config":"abc"}`)
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL}

	run, err := c.GenerateJITRunnerConfig(context.Background(), "", "tok", "o", "r", "n", []string{"ci-runner"})
	if err != nil || run.ID != 7 || run.Encoded != "abc" {
		t.Fatalf("generate: %+v %v", run, err)
	}
	if got["name"] != "n" || got["runner_group_id"] != float64(1) {
		t.Fatalf("request: %v", got)
	}
	if err := c.DeleteRunner(context.Background(), "", "tok", "o", "r", 7); err != nil {
		t.Fatalf("delete of a gone runner: %v", err)
	}
}
