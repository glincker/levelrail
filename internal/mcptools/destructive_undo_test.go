package mcptools

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// destructiveUndo states how one destructive tool is reversed.
//
// via is the tool that reverses it, empty when nothing does. test is
// "dir/file_test.go:TestName" under internal/, set only when that test runs the
// reversing step and checks the state came back.
type destructiveUndo struct {
	via  string
	test string
	note string
}

var destructiveUndoInventory = map[string]destructiveUndo{
	"abort_canary":                     {via: "start_canary", test: "mcptools/destructive_undo_paths_test.go:TestUndoAbortCanary", note: "stages start over"},
	"add_scheduled_task":               {via: "update_scheduled_task", note: "disables the task; runs already made stay"},
	"apply_build_cache_prune":          {note: "removed cache is rebuilt, not restored"},
	"apply_image_gc":                   {note: "deleted images are not kept"},
	"apply_resources":                  {note: "prune deletes apps for good"},
	"apply_server_settings_copy":       {note: "earlier server settings are not stored"},
	"bulk_delete_apps":                 {note: "calls deleteApp without the recently-deleted reservation"},
	"cancel_backup_run":                {note: "a cancelled run cannot be resumed"},
	"cancel_deploy":                    {via: "deploy_app", note: "new attempt; the serving release was untouched"},
	"clear_app_load_balancer":          {via: "set_app_load_balancer", test: "mcptools/destructive_undo_paths_test.go:TestUndoClearAppLoadBalancer", note: "needs the earlier config read beforehand"},
	"delete_domain_wellknown_file":     {via: "set_domain_wellknown_file", test: "mcptools/destructive_undo_paths_test.go:TestUndoDeleteDomainWellKnownFile", note: "needs the earlier content read beforehand"},
	"delete_model":                     {note: "weights volume is kept, the model config is not"},
	"drain_node":                       {note: "nothing moves the workloads back"},
	"format_new_disk":                  {note: "erases the disk"},
	"manage_sandbox":                   {note: "delete removes the disk; exec cannot be unrun"},
	"move_compose_stack":               {via: "move_compose_stack", note: "move it back to the first node"},
	"pause_database_backup":            {via: "pause_database_backup", test: "api/backup_schedule_pause_test.go:TestHandlePauseResumeBackupSchedule", note: "paused=false; runs missed while paused are not made up"},
	"promote_canary":                   {via: "rollback_app_to_deploy", test: "mcptools/destructive_undo_paths_test.go:TestUndoPromoteCanary", note: "roll back to the earlier deploy"},
	"prune_system":                     {note: "removed volumes and images are gone"},
	"renew_domain_certificate":         {note: "a reissue cannot be taken back"},
	"reset_preview_data":               {note: "preview databases are deleted and reseeded"},
	"revoke_model_key":                 {note: "the key cannot be restored"},
	"rollback_app":                     {via: "rollback_app_to_deploy", test: "mcptools/destructive_undo_paths_test.go:TestUndoRollbackApp", note: "roll back to the newer deploy"},
	"rollback_app_to_deploy":           {via: "rollback_app_to_deploy", test: "mcptools/destructive_undo_paths_test.go:TestUndoRollbackAppToDeploy", note: "roll back to the newer deploy"},
	"rollback_release_group":           {via: "rollback_app_to_deploy", test: "mcptools/destructive_undo_paths_test.go:TestUndoRollbackReleaseGroup", note: "app by app"},
	"rollback_volume_snapshot":         {note: "ZFS destroys newer data; Btrfs keeps a copy that no tool restores"},
	"run_app_command":                  {note: "whatever the command did stays"},
	"run_go_live":                      {note: "no tool restores replaced DNS records"},
	"run_held_preview":                 {note: "the pull request code has already run"},
	"run_scheduled_task":               {note: "whatever the task did stays"},
	"run_sqlite_move":                  {via: "run_sqlite_move", note: "action=undo; rows written to Postgres since the switch stay there"},
	"start_canary":                     {via: "abort_canary", test: "api/canary_test.go:TestCanaryAbortAndGuards", note: "only until the canary is promoted"},
	"start_runtime_update":             {note: "no downgrade tool"},
	"stop_database":                    {via: "start_database", test: "api/database_stop_start_test.go:TestHandleStartDatabase_Success", note: "desired state only; data is kept"},
	"sweep_stale_preview_environments": {note: "torn down previews lose their data"},
	"teardown_preview":                 {note: "preview databases are deleted"},
	"unbind_storage_bucket":            {via: "bind_storage_bucket", test: "mcptools/destructive_undo_paths_test.go:TestUndoUnbindStorageBucket", note: "bucket and objects are kept"},
	"update_scheduled_task":            {via: "update_scheduled_task", test: "mcptools/destructive_undo_paths_test.go:TestUndoUpdateScheduledTask", note: "needs the earlier values; runs already made stay"},
}

const destructiveUndoDoc = "../../docs/agent-undo.md"

func TestDestructiveToolUndoInventory(t *testing.T) {
	total, tested, manual := 0, 0, 0
	for name, m := range toolTable {
		if m.Class != ClassDestructive {
			continue
		}
		total++
		u, ok := destructiveUndoInventory[name]
		if !ok {
			t.Errorf("destructive tool %q is missing from destructiveUndoInventory", name)
			continue
		}
		switch {
		case u.test != "":
			tested++
		case u.via != "":
			manual++
		}
	}
	for name, u := range destructiveUndoInventory {
		if m, ok := toolTable[name]; !ok || m.Class != ClassDestructive {
			t.Errorf("inventory entry %q is not a destructive tool", name)
		}
		if u.note == "" {
			t.Errorf("inventory entry %q has no note", name)
		}
		if _, ok := toolTable[u.via]; u.via != "" && !ok {
			t.Errorf("inventory entry %q: undo tool %q does not exist", name, u.via)
		}
		if u.test == "" {
			continue
		}
		if u.via == "" {
			t.Errorf("inventory entry %q names a test but no undo tool", name)
		}
		if !testFuncExists(t, u.test) {
			t.Errorf("inventory entry %q: test %q does not exist", name, u.test)
		}
	}
	line := fmt.Sprintf("%d of %d destructive agent tools have a tested undo", tested, total)
	t.Logf("%s (%d more have an untested way back, %d have none)", line, manual, total-tested-manual)
	doc, err := os.ReadFile(destructiveUndoDoc)
	if err != nil {
		t.Fatalf("read docs page: %v", err)
	}
	if !strings.Contains(string(doc), line) {
		t.Errorf("%s must state %q", destructiveUndoDoc, line)
	}
}

func testFuncExists(t *testing.T, ref string) bool {
	t.Helper()
	file, fn, ok := strings.Cut(ref, ":")
	if !ok || !strings.HasSuffix(file, "_test.go") || !strings.HasPrefix(fn, "Test") {
		return false
	}
	f, err := parser.ParseFile(token.NewFileSet(), filepath.Join("..", file), nil, parser.SkipObjectResolution)
	if err != nil {
		t.Logf("parse %s: %v", file, err)
		return false
	}
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv == nil && fd.Name.Name == fn {
			return true
		}
	}
	return false
}
