package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRun_JobsSparkPreset(t *testing.T) {
	var created scheduledTaskRequest
	var oneShot map[string]any
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/apps/spark-local/jobs":
			_ = json.NewDecoder(r.Body).Decode(&created)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"sct_1","name":"wc"}`))
		case "/api/v1/jobs/runs", "/api/v1/jobs":
			_ = json.NewDecoder(r.Body).Decode(&oneShot)
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"id":"job_1","app":"spark-local","state":"Running"}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(api.Close)
	call := func(args ...string) int {
		var so, se bytes.Buffer
		args = append(args, "--token", "t", "--api-url", api.URL)
		return run("levelrail-cli-test", args, &so, &se, envMap())
	}
	if code := call("jobs", "create", "spark-local", "wc", "--schedule", "0 3 * * *", "--spark", "/j/wc.py", "--spark-arg", "a", "--spark-arg", "b", "--spark-master", "local[*]"); code != 0 {
		t.Fatalf("create exit %d", code)
	}
	if created.Spark == nil || created.Spark.Application != "/j/wc.py" || len(created.Spark.Args) != 2 || created.Spark.Master != "local[*]" {
		t.Fatalf("spark body = %+v", created.Spark)
	}
	if code := call("jobs", "run", "spark-local", "--spark", "/j/wc.py"); code != 0 {
		t.Fatalf("run exit %d", code)
	}
	if sp, _ := oneShot["spark"].(map[string]any); sp["application"] != "/j/wc.py" {
		t.Fatalf("one-shot body = %v", oneShot)
	}
}
