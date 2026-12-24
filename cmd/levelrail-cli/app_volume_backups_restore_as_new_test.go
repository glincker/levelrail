package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// TestRun_AppVolumeBackupsRestoreAsNew_CallsAPI checks the request reaches the server in the expected shape, with no confirmation gate.
func TestRun_AppVolumeBackupsRestoreAsNew_CallsAPI(t *testing.T) {
	var gotPath string
	var gotBody triggerVolumeCloneRestoreRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(volumeCloneRestoreResource{
			ID: "vcr_1", SourceServiceName: "web", SourceVolumeName: "data",
			NewVolumeName: "clone-web-data-abc123", BackupHistoryID: gotBody.BackupID, Status: "running",
		})
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"app-volume-backups", "restore-as-new", "web", "data", "--backup", "bkh_1", "--api-url", srv.URL}, &stdout, &stderr, envMap())
	if got != exitOK {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitOK, stdout.String(), stderr.String())
	}
	if gotPath != "/api/v1/apps/web/volumes/data/restore-as-new" {
		t.Errorf("path = %q, want /api/v1/apps/web/volumes/data/restore-as-new", gotPath)
	}
	if gotBody.BackupID != "bkh_1" {
		t.Errorf("request body = %+v, want backup_id=bkh_1", gotBody)
	}
	if !strings.Contains(stdout.String(), "vcr_1") {
		t.Errorf("stdout = %q, want the started clone-restore id", stdout.String())
	}
}

func TestRun_AppVolumeBackupsRestoreAsNew_WithExplicitNewVolumeName(t *testing.T) {
	var gotBody triggerVolumeCloneRestoreRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(volumeCloneRestoreResource{ID: "vcr_1", NewVolumeName: gotBody.NewVolumeName, Status: "running"})
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{
		"app-volume-backups", "restore-as-new", "web", "data",
		"--backup", "bkh_1", "--new-volume-name", "web-data-inspect",
		"--api-url", srv.URL,
	}, &stdout, &stderr, envMap())
	if got != exitOK {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitOK, stdout.String(), stderr.String())
	}
	if gotBody.NewVolumeName != "web-data-inspect" {
		t.Errorf("request body = %+v, want new_volume_name=web-data-inspect", gotBody)
	}
}

func TestRun_AppVolumeBackupsRestoreAsNew_MissingBackupID(t *testing.T) {
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"app-volume-backups", "restore-as-new", "web", "data"}, &stdout, &stderr, envMap())
	if got != exitValidation {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitValidation, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "--backup is required") {
		t.Errorf("stderr = %q, want a missing --backup error", stderr.String())
	}
}

func TestRun_AppVolumeBackupsRestoreAsNew_MissingArgs(t *testing.T) {
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"app-volume-backups", "restore-as-new", "web", "--backup", "bkh_1"}, &stdout, &stderr, envMap())
	if got != exitUsage {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitUsage, stdout.String(), stderr.String())
	}
}

// TestRun_AppVolumeBackupsRestoreAsNew_JSONOutput proves --json prints
// exactly the decoded response and nothing else, the same contract every
// other --json-capable command in this CLI carries.
func TestRun_AppVolumeBackupsRestoreAsNew_JSONOutput(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(volumeCloneRestoreResource{
			ID: "vcr_1", SourceServiceName: "web", SourceVolumeName: "data",
			NewVolumeName: "clone-web-data-abc123", BackupHistoryID: "bkh_1", Status: "running",
		})
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"app-volume-backups", "restore-as-new", "web", "data", "--backup", "bkh_1", "--json", "--api-url", srv.URL}, &stdout, &stderr, envMap())
	if got != exitOK {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitOK, stdout.String(), stderr.String())
	}
	var got2 volumeCloneRestoreResource
	if err := json.Unmarshal(stdout.Bytes(), &got2); err != nil {
		t.Fatalf("decode stdout as JSON: %v (stdout=%q)", err, stdout.String())
	}
	if got2.ID != "vcr_1" || got2.NewVolumeName != "clone-web-data-abc123" {
		t.Errorf("decoded stdout = %+v, want id=vcr_1 new_volume_name=clone-web-data-abc123", got2)
	}
}

// volumeSwitchServer is an app "web" on one server. A restart makes its volumes live, as the reconciler would.
type volumeSwitchServer struct {
	mu      sync.Mutex
	volumes []appVolumeResource
	live    []appVolumeResource
	// volumesAfter, when set, is what the app holds once the restore ran.
	volumesAfter []appVolumeResource
	app          map[string]any
	// status answers a "METHOD /path" with this code; a 5xx restart only once.
	status  map[string]int
	outcome string
	onCall  func(call string)
	pending bool
	paused  bool
	// extra are containers beside the app's own; health and ready describe the latter.
	extra    []map[string]any
	health   string
	ready    string
	hidden   bool
	restored string
	restarts int
	calls    []string
}

func (s *volumeSwitchServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/apps/web")
	call := r.Method + " " + path
	if r.Method != http.MethodGet {
		s.calls = append(s.calls, call)
	}
	if s.onCall != nil {
		s.onCall(call)
	}
	if code := s.status[call]; code != 0 {
		// A 5xx is ambiguous: the restart happened, only its answer was lost.
		if code >= 500 && path == "/restart" {
			s.restarts++
			s.live = s.volumes
			delete(s.status, call)
		}
		w.WriteHeader(code)
		reply(map[string]string{"error": "refused by test"})
		return
	}
	switch path {
	case "":
		app := map[string]any{"name": "web", "volumes": s.volumes}
		maps.Copy(app, s.app)
		reply(app)
	case "/compose":
		// What the server answers for a plain app, pinned by TestGetComposeStack_PlainApp.
		reply(plainComposeAnswer("web"))
	case "/volumes/data/restore-to":
		var req map[string]string
		_ = json.NewDecoder(r.Body).Decode(&req)
		s.restored = req["new_volume_name"]
		w.WriteHeader(http.StatusAccepted)
		reply(map[string]string{"id": "vcr_1", "new_volume_name": s.restored})
	case "/volumes/data/clone-restores":
		if s.volumesAfter != nil {
			s.volumes = s.volumesAfter
		}
		reply([]volumeCloneRestoreResource{{ID: "vcr_0", Status: "failed"}, {ID: "vcr_1", NewVolumeName: s.restored, Status: "succeeded"}})
	case "/volumes":
		var req setAppVolumesRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		s.volumes = req.Volumes
		reply(req)
	case "/pending-changes":
		reply(map[string]any{"pending": s.pending, "changes": []map[string]any{{"kind": "env", "keys": []string{"DEBUG"}}}})
	case "/status":
		reply(map[string]any{"conditions": []map[string]string{{"Type": "Ready", "Status": cmp.Or(s.ready, "True")}}})
	case "/apply-pending":
		// Nothing is ever pending here, as for an app without an applied snapshot.
		w.WriteHeader(http.StatusAccepted)
		reply(map[string]string{})
	case "/restart":
		s.restarts++
		s.live = s.volumes
		reply(map[string]any{"name": "web"})
	case "/deploys/latest", fmt.Sprintf("/deploys/d%d", s.restarts):
		reply(map[string]string{"id": fmt.Sprintf("d%d", s.restarts), "outcome": cmp.Or(s.outcome, "healthy"), "outcome_reason": "health check failed"})
	case "/containers":
		own := runningContainer("web-new", s.live...)
		if s.health != "" {
			own["health"] = map[string]string{"status": s.health}
		}
		if s.hidden {
			own["unavailable"] = []string{"health"}
		}
		reply(append([]map[string]any{own}, s.extra...))
	default:
		reply(map[string]any{"target_id": "t1", "schedule": "0 3 * * *", "paused": s.paused})
	}
}

func plainComposeAnswer(app string) map[string]any {
	return map[string]any{"app_id": app, "phase": "running", "services": []map[string]any{{"key": app, "name": app, "ready": "True"}}}
}

func TestComposeStackOf(t *testing.T) {
	member := func(revision int) map[string]any {
		return map[string]any{"app_id": "shop", "phase": "running", "revision": revision, "services": []map[string]any{{"key": "web", "name": "shop-web", "ready": "True"}}}
	}
	previewCopy := member(0)
	delete(previewCopy, "revision")
	tests := map[string]struct {
		app, want string
		answers   map[string]any
	}{
		"plain app":                         {"shop-web", "", map[string]any{"shop-web": plainComposeAnswer("shop-web")}},
		"plain app beside a like-named one": {"shop-web", "", map[string]any{"shop-web": plainComposeAnswer("shop-web"), "shop": plainComposeAnswer("shop")}},
		"stack service":                     {"shop-web", "shop", map[string]any{"shop": member(3)}},
		"stack without a revision":          {"shop-web", "shop", map[string]any{"shop": previewCopy}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				answer, ok := tc.answers[strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/v1/apps/"), "/compose")]
				if !ok {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				_ = json.NewEncoder(w).Encode(answer)
			}))
			defer srv.Close()
			got, err := composeStackOf(t.Context(), NewClient(srv.URL, ""), tc.app)
			if err != nil || got != tc.want {
				t.Fatalf("composeStackOf(%q) = %q, %v, want %q", tc.app, got, err, tc.want)
			}
		})
	}
}

func runningContainer(name string, volumes ...appVolumeResource) map[string]any {
	mounts := []map[string]string{}
	for _, v := range volumes {
		mounts = append(mounts, map[string]string{"type": "volume", "source": "app-web-" + v.Name, "target": v.ContainerPath})
	}
	return map[string]any{"name": name, "state": "running", "mounts": mounts}
}

func dataVolume() []appVolumeResource {
	return []appVolumeResource{{Name: "data", ContainerPath: "/data"}}
}

func runVolumeSwitch(t *testing.T, s *volumeSwitchServer, extra ...string) (code int, stdout, stderr string) {
	t.Helper()
	srv := httptest.NewServer(s)
	defer srv.Close()
	var out, errOut bytes.Buffer
	args := append([]string{"app-volume-backups", "restore-as-new", "web", "data", "--backup", "bkh_1", "--switch", "--api-url", srv.URL}, extra...)
	code = run("levelrail-cli-test", args, &out, &errOut, envMap())
	return code, out.String(), errOut.String()
}

func TestRestoreAsNewSwitchMountsRestoredVolume(t *testing.T) {
	s := &volumeSwitchServer{volumes: []appVolumeResource{{Name: "cache", ContainerPath: "/cache"}, {Name: "data", ContainerPath: "/data"}}}
	code, stdout, stderr := runVolumeSwitch(t, s, "--yes", "--app-yaml-checked")
	if code != exitOK {
		t.Fatalf("exit = %d (stdout=%q stderr=%q)", code, stdout, stderr)
	}
	logical, ok := strings.CutPrefix(s.restored, "app-web-")
	if !ok || s.live[1] != (appVolumeResource{Name: logical, ContainerPath: "/data"}) || s.live[0].Name != "cache" {
		t.Fatalf("restored %q, running volumes = %+v", s.restored, s.live)
	}
	want := []string{
		"POST /volumes/data/restore-to", "POST /apply-pending", "POST /volumes/data/backup-schedule/pause", "PUT /volumes",
		"POST /restart", "PUT /volumes/" + logical + "/backup-schedule",
	}
	if strings.Join(s.calls, "\n") != strings.Join(want, "\n") {
		t.Errorf("calls = %v, want %v", s.calls, want)
	}
	// Going back must restart by itself: the server may see no pending change.
	if !strings.Contains(stdout, "apps volumes attach web --name data --path /data\n  levelrail-cli-test apps restart web\n") {
		t.Errorf("stdout = %q, want the way back with a restart", stdout)
	}
	if !strings.Contains(stderr, "retention buckets and hooks are not copied") {
		t.Errorf("stderr = %q, want what is not copied", stderr)
	}
	if !strings.Contains(stderr, "leaves its\n  backup schedule paused") {
		t.Errorf("stderr = %q, want the app.yaml warning", stderr)
	}
}

func TestRestoreAsNewSwitchRefusesUnchanged(t *testing.T) {
	yes := []string{"--yes", "--app-yaml-checked"}
	tests := map[string]struct {
		server  *volumeSwitchServer
		args    []string
		wantErr string
	}{
		"no confirmation":        {&volumeSwitchServer{}, nil, "pass --yes"},
		"app.yaml not confirmed": {&volumeSwitchServer{}, yes[:1], "pass --app-yaml-checked"},
		"name cannot be mounted": {&volumeSwitchServer{}, append([]string{"--new-volume-name", "clone-web-data"}, yes...), "cannot mount"},
		"per-node service":       {&volumeSwitchServer{app: map[string]any{"workload": "per-node"}}, yes, "several servers"},
		"replica elsewhere":      {&volumeSwitchServer{app: map[string]any{"replica_nodes": []string{"", "node-2"}}}, yes, "several servers"},
		"managed by a stack":     {&volumeSwitchServer{app: map[string]any{"managed_by_stack": "shop"}}, yes, "managed by stack"},
		"runs to completion":     {&volumeSwitchServer{app: map[string]any{"health": map[string]string{"restart": "on-failure:3"}}}, yes, "runs to completion"},
		"stopped app":            {&volumeSwitchServer{app: map[string]any{"suspended": true}}, yes, "start it first"},
		"other changes pending":  {&volumeSwitchServer{pending: true}, yes, "saved changes that are not applied yet (env DEBUG)"},
		"stack not readable":     {&volumeSwitchServer{status: map[string]int{"GET /compose": http.StatusForbidden}}, yes, "compose stack"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			tc.server.volumes = dataVolume()
			code, _, stderr := runVolumeSwitch(t, tc.server, tc.args...)
			if code == exitOK || !strings.Contains(stderr, tc.wantErr) {
				t.Fatalf("exit = %d, stderr = %q, want %q", code, stderr, tc.wantErr)
			}
			if len(tc.server.calls) != 0 {
				t.Errorf("calls = %v, want none", tc.server.calls)
			}
		})
	}
}

func TestRestoreAsNewSwitchFailureKeepsOldVolume(t *testing.T) {
	const resume = "POST /volumes/data/backup-schedule/resume"
	tests := map[string]struct {
		server       *volumeSwitchServer
		wantErr      string
		wantCode     int
		wantRestarts int
		wantLast     string
	}{
		"volumes changed during the restore": {
			&volumeSwitchServer{volumesAfter: []appVolumeResource{{Name: "data", ContainerPath: "/moved"}}},
			"changed during the restore", exitValidation, 0, "POST /volumes/data/restore-to",
		},
		"volumes changed right before the write": {
			editedWhilePausing(), "changed during the restore", exitValidation, 0, resume,
		},
		"changes saved during the restore": {
			pendingAfterRestore(), "saved changes that are not applied yet", exitValidation, 0, "POST /volumes/data/restore-to",
		},
		"protected environment": {
			&volumeSwitchServer{status: map[string]int{"POST /apply-pending": http.StatusConflict}},
			"was not changed", exitAPIError, 0, "POST /apply-pending",
		},
		"restart refused": {
			&volumeSwitchServer{status: map[string]int{"POST /restart": http.StatusLocked}},
			"set back to", exitAPIError, 0, resume,
		},
		"restart answer lost": {
			&volumeSwitchServer{status: map[string]int{"POST /restart": http.StatusInternalServerError}},
			"set back to", exitAPIError, 2, resume,
		},
		"rollout failed": {&volumeSwitchServer{outcome: "failed"}, "health check failed", exitDeployFailed, 2, resume},
		"resume failed": {
			&volumeSwitchServer{outcome: "failed", status: map[string]int{resume: http.StatusInternalServerError}},
			`backup schedule of "data" is still paused`, exitDeployFailed, 2, resume,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			s := tc.server
			s.volumes = dataVolume()
			code, stdout, stderr := runVolumeSwitch(t, s, "--yes", "--app-yaml-checked")
			if code != tc.wantCode || !strings.Contains(stderr, tc.wantErr) || strings.Contains(stdout, "now runs on") {
				t.Fatalf("exit = %d, want %d; stdout = %q; stderr = %q, want %q", code, tc.wantCode, stdout, stderr, tc.wantErr)
			}
			if s.restarts != tc.wantRestarts || s.calls[len(s.calls)-1] != tc.wantLast {
				t.Errorf("restarts = %d, want %d; calls = %v, want last %q", s.restarts, tc.wantRestarts, s.calls, tc.wantLast)
			}
			if slices.Contains(s.calls, "PUT /volumes") != (s.restarts > 0 || name == "restart refused") {
				t.Errorf("calls = %v, volume write not expected here", s.calls)
			}
			if s.volumes[0].Name != "data" || (s.restarts > 0 && s.live[0].Name != "data") {
				t.Errorf("app volumes = %+v, running = %+v, want data", s.volumes, s.live)
			}
			for _, c := range s.calls {
				if strings.HasPrefix(c, "PUT /volumes/") {
					t.Errorf("schedule copied by %q before the app ran on the new volume", c)
				}
			}
		})
	}
}

func TestRestoreAsNewSwitchReportsUncopiedSchedule(t *testing.T) {
	const name = "app-web-data-rabcdef"
	s := &volumeSwitchServer{volumes: dataVolume(), status: map[string]int{"PUT /volumes/data-rabcdef/backup-schedule": http.StatusInternalServerError}}
	code, stdout, stderr := runVolumeSwitch(t, s, "--yes", "--app-yaml-checked", "--new-volume-name", name)
	if code == exitOK || !strings.Contains(stdout, `backup schedule of "data" is paused`) {
		t.Fatalf("exit = %d, stdout = %q, stderr = %q, want a failure that names the paused schedule", code, stdout, stderr)
	}
}

// Another volume edit lands while the rollout fails, and the caller's context has ended by then.
func TestSwitchAppVolumeUndoSurvivesEndedContextAndKeepsOtherEdits(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &volumeSwitchServer{volumes: dataVolume()}
	s.onCall = func(call string) {
		if call == "POST /restart" && s.restarts == 0 {
			s.volumes = append(s.volumes, appVolumeResource{Name: "uploads", ContainerPath: "/uploads"})
			cancel()
		}
	}
	srv := httptest.NewServer(s)
	defer srv.Close()
	plan := volumeSwitchPlan{app: "web", from: "data", to: "data-r1", path: "/data", before: dataVolume()}
	err := switchAppVolume(ctx, apiclient.NewClient(srv.URL, ""), plan, "", time.Minute, &volumeSwitchResult{})
	if err == nil {
		t.Fatal("switch succeeded, want the ended context reported")
	}
	want := []appVolumeResource{{Name: "data", ContainerPath: "/data"}, {Name: "uploads", ContainerPath: "/uploads"}}
	if !slices.Equal(s.volumes, want) || !slices.Equal(s.live, want) {
		t.Errorf("app volumes = %+v, running = %+v, want %+v", s.volumes, s.live, want)
	}
	if last := s.calls[len(s.calls)-1]; last != "POST /volumes/data/backup-schedule/resume" {
		t.Errorf("last call = %q, want the schedule resumed", last)
	}
}

func editedWhilePausing() *volumeSwitchServer {
	s := &volumeSwitchServer{}
	s.onCall = func(call string) {
		if call == "POST /volumes/data/backup-schedule/pause" {
			s.volumes = append(s.volumes, appVolumeResource{Name: "uploads", ContainerPath: "/uploads"})
		}
	}
	return s
}

func pendingAfterRestore() *volumeSwitchServer {
	s := &volumeSwitchServer{}
	s.onCall = func(call string) { s.pending = s.pending || call == "POST /volumes/data/restore-to" }
	return s
}

func TestRestoreAsNewSwitchWarnsAboutPausedSchedule(t *testing.T) {
	s := &volumeSwitchServer{volumes: dataVolume(), paused: true}
	code, stdout, stderr := runVolumeSwitch(t, s, "--yes", "--app-yaml-checked", "--new-volume-name", "app-web-data-rabcdef")
	if code != exitOK {
		t.Fatalf("exit = %d (stdout=%q stderr=%q)", code, stdout, stderr)
	}
	const want = "app-volume-backups schedule resume web data-rabcdef"
	if !strings.Contains(stderr, want) || !strings.Contains(stdout, "warning: ") || !strings.Contains(stdout, want) {
		t.Errorf("plan = %q, result = %q, want both to say how to resume the paused backups", stderr, stdout)
	}
	if last := s.calls[len(s.calls)-1]; last != "POST /volumes/data-rabcdef/backup-schedule/pause" {
		t.Errorf("last call = %q, want the copy paused", last)
	}
}

func TestRestoreAsNewSwitchWarnsWhenMountsAreHidden(t *testing.T) {
	s := &volumeSwitchServer{volumes: dataVolume(), hidden: true}
	code, stdout, stderr := runVolumeSwitch(t, s, "--yes", "--app-yaml-checked")
	if code == exitOK || strings.Contains(stdout, "now runs on") || !strings.Contains(stdout, "could not show which volume") {
		t.Fatalf("exit = %d, stdout = %q, stderr = %q, want a warning and no success", code, stdout, stderr)
	}
	if s.volumes[0].Name == "data" {
		t.Error("the healthy app was switched back")
	}
}

func TestLookAtMounts(t *testing.T) {
	const before = "2020-01-01T00:00:00Z"
	held := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	onNew := []appVolumeResource{{Name: "data-r1", ContainerPath: "/data"}}
	old := []map[string]any{runningContainer("web-old", dataVolume()...), runningContainer("web-old-r1", dataVolume()...)}
	twoOld := append(slices.Clone(old), runningContainer("web-older", dataVolume()...))
	unread := []map[string]any{{"state": "running", "unavailable": []string{"live_inspect"}}}
	tests := map[string]struct {
		server *volumeSwitchServer
		before string
		want   mountsSeen
	}{
		"new one ready":                  {&volumeSwitchServer{health: "healthy"}, "", mountsMoved},
		"new one starting":               {&volumeSwitchServer{health: "starting"}, "", mountsWaiting},
		"old one still serving":          {&volumeSwitchServer{extra: old}, "", mountsWaiting},
		"old one held for rollback":      {&volumeSwitchServer{extra: old, app: map[string]any{"previous_release_held_until": held}}, before, mountsMoved},
		"unchanged hold, two releases":   {&volumeSwitchServer{extra: old, app: map[string]any{"previous_release_held_until": held}}, held, mountsMoved},
		"unchanged hold, three releases": {&volumeSwitchServer{extra: twoOld, app: map[string]any{"previous_release_held_until": held}}, held, mountsWaiting},
		"hold is over":                   {&volumeSwitchServer{extra: old, app: map[string]any{"previous_release_held_until": before}}, "", mountsWaiting},
		"one not readable now":           {&volumeSwitchServer{extra: unread}, "", mountsUnreadable},
		"mounts never shown":             {&volumeSwitchServer{hidden: true}, "", mountsHidden},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			tc.server.live = onNew
			srv := httptest.NewServer(tc.server)
			defer srv.Close()
			plan := volumeSwitchPlan{app: "web", from: "data", to: "data-r1", path: "/data"}
			if got := lookAtMounts(context.Background(), apiclient.NewClient(srv.URL, ""), plan, tc.before); got != tc.want {
				t.Errorf("lookAtMounts = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRestoreAsNewSwitchNeedsReadyApp(t *testing.T) {
	s := &volumeSwitchServer{volumes: dataVolume(), ready: "Unknown"}
	code, stdout, stderr := runVolumeSwitch(t, s, "--yes", "--app-yaml-checked", "--timeout", "1s")
	if code != exitDeployTimeout || strings.Contains(stdout, "now runs on") || s.volumes[0].Name != "data" {
		t.Fatalf("exit = %d, stdout = %q, stderr = %q, volumes = %+v, want a timeout and the old volume", code, stdout, stderr, s.volumes)
	}
}
