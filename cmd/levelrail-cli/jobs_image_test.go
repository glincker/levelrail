package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRun_JobsRunImage(t *testing.T) {
	code7 := 7
	var got apiclient.ImageJobRequest
	polls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		job := apiclient.ImageJob{ID: "ij_1", Status: "starting"}
		switch {
		case r.URL.Path == "/api/v1/projects":
			_, _ = w.Write([]byte(`[{"id":"proj_1","name":"shop"}]`))
			return
		case strings.HasSuffix(r.URL.Path, "/environments"):
			_, _ = w.Write([]byte(`[{"id":"env_1","project_id":"proj_1","name":"staging"}]`))
			return
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/projects/proj_1/image-jobs":
			_ = json.NewDecoder(r.Body).Decode(&got)
			w.WriteHeader(http.StatusAccepted)
		case r.URL.Path == "/api/v1/projects/proj_1/image-jobs/ij_1":
			polls++
			switch polls {
			case 1:
				job.Status, job.Output = "running", "one\n"
			case 2:
				// The server dropped "one\ntwo\n" before this tail.
				job.Status, job.Output, job.OutputStart = "running", "three\n", 8
			default:
				job.Status, job.Output, job.OutputStart = "failed", "three\nfour\n", 8
				job.ExitCode, job.Reason = &code7, "the command exited with code 7"
			}
		default:
			t.Errorf("unexpected call %s %s", r.Method, r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(job)
	}))
	defer srv.Close()

	lookup := func(k string) (string, bool) { return "from-local-env", k == "LOCAL_TOKEN" }
	var stdout, stderr bytes.Buffer
	code := run("levelrail-cli-test", []string{
		"jobs", "run", "--image", "alpine:3", "--project", "shop", "--environment", "staging", "--env", "A=1", "--secret", "TOKEN=env:LOCAL_TOKEN",
		"--cpu", "0.5", "--memory", "128", "--timeout", "2m", "--poll", "1ms", "--token", "t", "--api-url", srv.URL, "--", "sh", "-c", "echo --image",
	}, &stdout, &stderr, lookup)
	if code != 7 {
		t.Fatalf("exit = %d, want the command's own 7, stderr %s", code, stderr.String())
	}
	if stdout.String() != "one\nthree\nfour\n" || !strings.Contains(stderr.String(), "4 bytes of output are not shown") {
		t.Fatalf("stdout = %q, stderr = %q", stdout.String(), stderr.String())
	}
	if got.Image != "alpine:3" || strings.Join(got.Command, "|") != "sh|-c|echo --image" || got.EnvironmentID != "env_1" || got.Env["A"] != "1" ||
		got.Secrets["TOKEN"] != "from-local-env" || got.CPULimitMillis != 500 || got.MemoryLimitMB != 128 || got.TimeoutSeconds != 120 {
		t.Fatalf("request = %+v", got)
	}
}

func TestRun_JobsRunImageRejects(t *testing.T) {
	for name, args := range map[string][]string{
		"no project":        {"--image", "alpine"},
		"an app name":       {"web", "--image", "alpine", "--project", "p"},
		"two commands":      {"--image", "alpine", "--project", "p", "--command", "a", "--", "b"},
		"an inline secret":  {"--image", "alpine", "--project", "p", "--secret", "K=plain"},
		"image as app name": {"alpine:3", "--", "true"},
	} {
		var stdout, stderr bytes.Buffer
		if code := run("levelrail-cli-test", append([]string{"jobs", "run", "--token", "t", "--api-url", "http://127.0.0.1:1"}, args...), &stdout, &stderr, envMap()); code != exitValidation {
			t.Errorf("%s: exit = %d, want %d, stderr %s", name, code, exitValidation, stderr.String())
		}
	}
}
