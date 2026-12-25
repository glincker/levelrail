package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

func TestFailureLocation(t *testing.T) {
	for _, tc := range []struct {
		name, class, detail, path string
		line                      int
	}{
		{"go package", "github.com/Org/web/internal/x", "    x_test.go:12: want 1", "internal/x/x_test.go", 12},
		{"go major version", "github.com/org/web/v2/pkg", "a_test.go:3: no", "pkg/a_test.go", 3},
		{"go other repository", "github.com/org/website/pkg", "a_test.go:3: no", "", 0},
		{"go class escape", "github.com/org/web/../../etc", "a_test.go:3: no", "", 0},
		{"pytest", "tests.test_a", "tests/test_a.py:7: AssertionError", "tests/test_a.py", 7},
		{"js skips dependencies", "a", "at f (/workspace/node_modules/j/i.js:1:2)\nat g (/workspace/src/a.test.ts:10:5)", "src/a.test.ts", 10},
		{"outside the workspace", "a", "/etc/x.py:1: no ../../x.py:2: no", "", 0},
		{"host and port", "a", "dial tcp example.com:443: refused", "", 0},
		{"line zero", "a", "src/a.py:0: no", "", 0},
		{"jvm frame", "com.x.FooTest", "at com.x.FooTest.a(FooTest.java:42)", "", 0},
	} {
		got, line, ok := failureLocation("org/web", store.PipelineTestFailure{Class: tc.class, Detail: tc.detail})
		if got != tc.path || line != tc.line || ok != (tc.path != "") {
			t.Errorf("%s: got %q:%d %v", tc.name, got, line, ok)
		}
	}
}

func TestPipelineCheckAnnotations(t *testing.T) {
	type sent struct {
		Output struct {
			Annotations []githubapp.CheckAnnotation `json:"annotations"`
		} `json:"output"`
	}
	var posts []sent
	private, reject := true, false
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(map[string]bool{"private": private})
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var in sent
		_ = json.Unmarshal(raw, &in)
		posts = append(posts, in)
		if reject && len(in.Output.Annotations) > 0 {
			w.WriteHeader(http.StatusUnprocessableEntity)
			return
		}
		_, _ = w.Write([]byte(`{"id":7}`))
	}))
	defer gh.Close()

	ctx := context.Background()
	rt, db := newPipelineProgressFixture(t, gh.URL)
	secretmask.Add("annotation-secret-value")
	f := &forge{kind: forgeGitHub, instanceURL: gh.URL, token: "t", repo: "org/web", github: &githubapp.Client{HTTP: gh.Client()}}
	def := &pipeline.Definition{Name: "ci"}
	post := func(id, isolation string) []sent {
		t.Helper()
		run := seedProgressRun(t, db, id, isolation)
		run.Status = store.PipelineStatusRunning
		rep := store.PipelineTestReport{RunID: id, JobKey: "test", Total: 60, Failed: 60, CreatedAt: time.Now().UTC()}
		for range 60 {
			rep.Failures = append(rep.Failures, store.PipelineTestFailure{Class: "tests", Name: "t @everyone", Message: "annotation-secret-value " + strings.Repeat("x", 900), Detail: "tests/a.py:4: no"})
		}
		if err := db.SavePipelineTestReport(ctx, rep); err != nil {
			t.Fatal(err)
		}
		jobs, err := db.ListPipelineJobs(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		posts = nil
		rt.syncPipelineChecks(ctx, db, f, run, def, jobs)
		return posts
	}

	got := post("a1", "")
	if len(got) != 1 || len(got[0].Output.Annotations) != 5 {
		t.Fatalf("want one check with the default 5 annotations: %+v", got)
	}
	a := got[0].Output.Annotations[0]
	if a.Path != "tests/a.py" || a.StartLine != 4 || a.EndLine != 4 || a.Level != "failure" {
		t.Fatalf("annotation: %+v", a)
	}
	if strings.Contains(a.Message, "annotation-secret-value") || strings.Contains(a.Title, "@everyone") || len(a.Message) > pipelineExcerptLineMax+3 {
		t.Fatalf("annotation text not made safe: %+v", a)
	}
	if got = post("a2", store.PipelineIsolationFork); len(got) != 1 || len(got[0].Output.Annotations) != 0 {
		t.Fatalf("fork output was quoted: %+v", got)
	}
	private = false
	if got = post("a3", ""); len(got) != 1 || len(got[0].Output.Annotations) != 0 {
		t.Fatalf("public repository output was quoted: %+v", got)
	}
	private, reject = true, true
	if got = post("a4", ""); len(got) != 2 || len(got[1].Output.Annotations) != 0 {
		t.Fatalf("a refused annotation must not lose the check: %+v", got)
	}
	if id, _, err := db.GetPipelineRunCheck(ctx, "a4", "test"); err != nil || id != 7 {
		t.Fatalf("check not recorded: %d %v", id, err)
	}
}
