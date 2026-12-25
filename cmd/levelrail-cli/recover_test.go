package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// recoverFake lists failures of each kind. A rerun that lands takes its item off the list.
type recoverFake struct {
	mu     sync.Mutex
	posts  []string
	status map[string]int
	lands  map[string]bool
	// changed edits an item on every read after the plan.
	changed    map[string]func(*apiclient.RecoveryItem)
	unreadable string
	// gone is left out of every read after the plan, and more marks those lists as cut off.
	gone        string
	more        bool
	reads       int
	pipelineEnd string
}

var recoverFakeAt = time.Date(2026, 5, 4, 9, 0, 0, 0, time.UTC)

func recoverFakeItems() []apiclient.RecoveryItem {
	at := recoverFakeAt
	return []apiclient.RecoveryItem{
		{Kind: "backup", ID: "bkp_1", Database: "main", TargetID: "tgt", Name: "main", FailedAt: at, CanRerun: true},
		{Kind: "job", ID: "job_1", App: "web", Name: "sync", Status: "missed", FailedAt: at, CanRerun: true, SideEffects: []string{"runs_command"}},
		{Kind: "function", ID: "inv_1", App: "hello", Name: "hello", FailedAt: at, CanRerun: true, SideEffects: []string{"sends_call"}},
		{Kind: "webhook", ID: "dlv_1", Name: "siem: \x1b[31mapps.deploy", FailedAt: at, Blocked: "disabled", BlockedText: "the webhook is switched off"},
		{Kind: "pipeline", ID: "run_1", App: "web", Name: "ci #1", FailedAt: at, CanRerun: true, SideEffects: []string{"runs_command"}, Rerun: &apiclient.RecoveryRerunEffects{Known: true}},
		{Kind: "pipeline", ID: "run_2", App: "web", Name: "ship #1", FailedAt: at, CanRerun: true, NeedsPick: true, PickReasons: []string{"deploys"}, PickText: "it can deploy an old commit",
			SideEffects: []string{"runs_command", "deploys"}, Rerun: &apiclient.RecoveryRerunEffects{Known: true, Targets: []string{"web"}}},
	}
}

func (f *recoverFake) recovery(kinds string) apiclient.Recovery {
	f.reads++
	res := apiclient.Recovery{Since: recoverFakeAt.Add(-time.Hour), Until: recoverFakeAt.Add(time.Hour), NotChecked: []string{}}
	for _, kind := range recoverKinds {
		if kinds != "" && !slices.Contains(strings.Split(kinds, ","), kind) {
			continue
		}
		k := apiclient.RecoveryKind{Kind: kind, State: "ok", More: f.more && f.reads > 1}
		if kind == f.unreadable {
			k.State = "not_checked"
			res.Kinds = append(res.Kinds, k)
			continue
		}
		for _, it := range recoverFakeItems() {
			if it.Kind != kind || (it.ID == f.gone && f.reads > 1) || (f.lands[it.ID] && slices.Contains(f.posts, it.ID)) {
				continue
			}
			if edit := f.changed[it.ID]; edit != nil && f.reads > 1 {
				edit(&it)
			}
			k.Items = append(k.Items, it)
		}
		res.Kinds = append(res.Kinds, k)
	}
	return res
}

func (f *recoverFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/")
	switch {
	case path == "recovery":
		_ = json.NewEncoder(w).Encode(f.recovery(r.URL.Query().Get("kind")))
	case r.Method == http.MethodPost:
		id := path
		for part, item := range map[string]string{"databases/main/backups": "bkp_1", "/job_1/run": "job_1", "/inv_1/retry": "inv_1", "/run_1/rerun": "run_1", "/run_2/rerun": "run_2"} {
			if strings.HasSuffix(path, part) {
				id = item
			}
		}
		f.posts = append(f.posts, id)
		if code := f.status[id]; code != 0 {
			w.WriteHeader(code)
			return
		}
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]string{"id": "new_" + id, "run_id": "new_" + id})
	case strings.HasSuffix(path, "/runs"):
		_, _ = w.Write([]byte("[]"))
	case strings.Contains(path, "/pipeline-runs/"):
		_ = json.NewEncoder(w).Encode(map[string]string{"id": "run_1", "status": f.pipelineEnd})
	default:
		// The last run succeeded: a missed run does not change it.
		last := recoverFakeAt.Add(-3 * time.Hour)
		_ = json.NewEncoder(w).Encode(scheduledTaskResource{ID: "job_1", Name: "sync", Command: []string{"run", "sync"}, Enabled: true, LastRunAt: &last, LastRunStatus: "success"})
	}
}

func TestRun_Recover(t *testing.T) {
	all := []string{"bkp_1", "job_1", "inv_1", "run_1"}
	tests := []struct {
		name      string
		args      []string
		fake      recoverFake
		wantExit  int
		wantPosts []string
		want      map[string]string
	}{
		{
			name: "dry run starts nothing", args: []string{"--dry-run"},
			want: map[string]string{"bkp_1": jobRFPlanned, "job_1": jobRFPlanned, "dlv_1": jobRFLeftOut, "run_1": jobRFPlanned, "run_2": recoverNeedsPick},
		},
		{name: "no terminal without yes", wantExit: exitValidation},
		{
			name: "runs in order, a deploying run needs a pick", args: []string{"--yes"}, wantPosts: all,
			want: map[string]string{"bkp_1": jobRFStarted, "job_1": jobRFStarted, "inv_1": jobRFStarted, "run_1": jobRFStarted, "run_2": recoverNeedsPick},
		},
		{
			name: "picked by id", args: []string{"--yes", "--kind", "pipeline", "--include", "run_2"}, wantPosts: []string{"run_1", "run_2"},
			want: map[string]string{"run_2": jobRFStarted},
		},
		{name: "unknown pick", args: []string{"--yes", "--include", "run_9"}, wantExit: exitValidation},
		{
			name: "forbidden is about one item", args: []string{"--yes"}, fake: recoverFake{status: map[string]int{"bkp_1": 403}},
			wantExit: exitAPIError, wantPosts: all, want: map[string]string{"bkp_1": jobRFRefused, "run_1": jobRFStarted},
		},
		{
			name: "rate limit ends the run", args: []string{"--yes"}, fake: recoverFake{status: map[string]int{"job_1": 429}},
			wantExit: exitAPIError, wantPosts: all[:2], want: map[string]string{"bkp_1": jobRFStarted, "job_1": jobRFRefused, "inv_1": jobRFNotTried, "run_1": jobRFNotTried},
		},
		{
			name: "lost answers are read again, never resent", args: []string{"--yes"},
			fake:     recoverFake{status: map[string]int{"bkp_1": 502, "inv_1": 502}, lands: map[string]bool{"bkp_1": true}},
			wantExit: exitAPIError, wantPosts: all, want: map[string]string{"bkp_1": jobRFStarted, "inv_1": jobRFUnclear, "run_1": jobRFStarted},
		},
		{
			name: "read again before each start", args: []string{"--yes"},
			fake: recoverFake{changed: map[string]func(*apiclient.RecoveryItem){
				"bkp_1": func(it *apiclient.RecoveryItem) { it.CanRerun, it.Blocked = false, "succeeded_since" },
				"run_1": func(it *apiclient.RecoveryItem) { it.NeedsPick, it.PickReasons = true, []string{"starts_pipelines"} },
			}},
			wantPosts: []string{"job_1", "inv_1"}, want: map[string]string{"bkp_1": recoverAlreadyFine, "run_1": jobRFLeftOut},
		},
		{
			name: "gone from a complete list", args: []string{"--yes", "--kind", "backup"}, fake: recoverFake{gone: "bkp_1"},
			want: map[string]string{"bkp_1": recoverAlreadyFine},
		},
		{
			name: "missing from a cut off list is not started", args: []string{"--yes", "--kind", "backup"}, fake: recoverFake{gone: "bkp_1", more: true},
			wantExit: exitAPIError, want: map[string]string{"bkp_1": jobRFNotChecked},
		},
		{
			name: "a cut off list confirms no lost answer", args: []string{"--yes", "--kind", "backup"},
			fake:     recoverFake{status: map[string]int{"bkp_1": 502}, lands: map[string]bool{"bkp_1": true}, more: true},
			wantExit: exitAPIError, wantPosts: all[:1], want: map[string]string{"bkp_1": jobRFUnclear},
		},
		{
			name: "unreadable kind is not a clean result", args: []string{"--dry-run"}, fake: recoverFake{unreadable: "backup"},
			wantExit: exitAPIError, want: map[string]string{"job_1": jobRFPlanned},
		},
		{
			name: "wait reports how the run ended", args: []string{"--yes", "--wait", "--poll", "1ms", "--kind", "pipeline"}, fake: recoverFake{pipelineEnd: "failed"},
			wantExit: exitDeployFailed, wantPosts: []string{"run_1"}, want: map[string]string{"run_1": jobRFFailed},
		},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			fake := &tc.fake
			srv := httptest.NewServer(fake)
			defer srv.Close()
			args := append([]string{"recover", "--json", "--api-url", srv.URL}, tc.args...)
			var stdout, stderr bytes.Buffer
			if got := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); got != tc.wantExit {
				t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, tc.wantExit, stdout.String(), stderr.String())
			}
			if !slices.Equal(fake.posts, tc.wantPosts) {
				t.Errorf("sent = %v, want %v", fake.posts, tc.wantPosts)
			}
			if strings.Contains(stderr.String(), "\x1b") {
				t.Error("server text was printed with control characters")
			}
			if tc.want == nil {
				return
			}
			var res recoverResult
			if err := json.Unmarshal(stdout.Bytes(), &res); err != nil {
				t.Fatalf("stdout is not one JSON document: %v (%q)", err, stdout.String())
			}
			results := map[string]string{}
			for _, g := range res.Kinds {
				for j := range g.Items {
					results[g.Items[j].ID] = g.Items[j].Result
				}
			}
			for id, want := range tc.want {
				if results[id] != want {
					t.Errorf("%s = %q, want %q (all: %v)", id, results[id], want, results)
				}
			}
		})
	}
}
