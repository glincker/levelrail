package e2e

import (
	"net/http"
	"testing"
)

func TestBackupHooks_Live(t *testing.T) {
	cp := startLiveCP(t)
	app := cp.name("hooks")
	cp.createApp(t, app, map[string]any{"volumes": []map[string]string{{"name": "data", "container_path": "/data"}}})
	cp.waitAppReady(t, app)

	var target struct {
		ID string `json:"id"`
	}
	cp.must(t, http.MethodPost, "/api/v1/backup-targets", map[string]any{
		"name": cp.name("target"), "provider": "local", "bucket": cp.name("bucket"), "encrypt_dumps": false,
	}, &target)
	volume := "/api/v1/apps/" + app + "/volumes/data"
	setHooks := func(pre, post string) {
		cp.must(t, http.MethodPut, volume+"/backup-policy", map[string]any{
			"retain_daily": 1, "retain_weekly": 0, "retain_monthly": 0,
			"pre_hook": pre, "post_hook": post, "quiesce": "",
		}, nil)
	}
	type run struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Error  string `json:"error"`
	}
	seen := map[string]bool{}
	backup := func() run {
		cp.must(t, http.MethodPost, volume+"/backups", map[string]any{"target_id": target.ID}, nil)
		var finished run
		liveEventually(t, liveDeployWait, "backup to finish", func() (bool, string) {
			var runs []run
			cp.must(t, http.MethodGet, volume+"/backups", nil, &runs)
			for _, r := range runs {
				if !seen[r.ID] && r.Status != "running" {
					finished = r
					return true, ""
				}
			}
			return false, "no finished run yet"
		})
		seen[finished.ID] = true
		return finished
	}
	exists := func(file string) bool {
		id := liveRunningContainer(t, app)
		if id == "" {
			t.Fatalf("no running container for %s", app)
		}
		_, err := liveDocker(t, "exec", id, "test", "-f", file)
		return err == nil
	}

	setHooks("echo pre > /data/pre.txt", "echo post > /data/post.txt")
	if got := backup(); got.Status != "succeeded" {
		t.Fatalf("backup with passing hooks = %+v, want succeeded", got)
	}
	for _, file := range []string{"/data/pre.txt", "/data/post.txt"} {
		if !exists(file) {
			t.Errorf("%s missing: the hook did not run in the app container", file)
		}
	}

	setHooks("exit 7", "")
	got := backup()
	if got.Status != "failed" {
		t.Fatalf("backup with a failing pre command = %+v, want failed", got)
	}
	if got.Error == "" {
		t.Error("failed backup carries no error message")
	}
}
