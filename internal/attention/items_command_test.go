package attention

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestCommandFor(t *testing.T) {
	t.Parallel()
	items := Build(Input{Failed: []apiclient.FailedDeployResource{{DeployAttemptResource: apiclient.DeployAttemptResource{ServiceName: "api"}}}})
	if len(items) != 1 || !strings.HasSuffix(items[0].Command, " attention fix deploy:api") {
		t.Fatalf("items = %+v", items)
	}
	for _, tc := range []struct{ kind, subject, suffix string }{
		{KindBackupOverdue, "pg", " attention fix backup_overdue:pg"},
		{"doctor", "a 'b'; rm", ` attention fix 'doctor:a '\''b'\''; rm'`},
		{KindDeviceLogin, "x", ""},
		{"app", "-rf", ""},
		{"app", "a\nb", ""},
	} {
		got := commandFor(newItem(Warning, tc.kind, tc.subject, ""))
		if (tc.suffix == "") != (got == "") || !strings.HasSuffix(got, tc.suffix) {
			t.Errorf("commandFor(%s, %q) = %q", tc.kind, tc.subject, got)
		}
	}
}

func TestCommandFor_EveryKindHasCommandOrReason(t *testing.T) {
	t.Parallel()
	params := map[string]string{"app": "web", "scope": "team", "scope_id": "t1", "project": "p1"}
	for _, kind := range Kinds() {
		cmd := commandFor(Item{ID: kind + ":x", Kind: kind, Subject: "x", Params: params})
		if (cmd == "") == (NoCommandReason(kind) == "") {
			t.Errorf("kind %s: command %q, reason %q, want exactly one", kind, cmd, NoCommandReason(kind))
		}
	}
}

// A new Kind constant must be listed, or the table above never sees it.
func TestKinds_ListsEveryKindConstant(t *testing.T) {
	t.Parallel()
	for _, file := range []string{"attention.go", "items.go"} {
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			spec, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			for i, name := range spec.Names {
				if !strings.HasPrefix(name.Name, "Kind") || i >= len(spec.Values) {
					continue
				}
				lit, ok := spec.Values[i].(*ast.BasicLit)
				if !ok {
					continue
				}
				if v, err := strconv.Unquote(lit.Value); err != nil || !slices.Contains(Kinds(), v) {
					t.Errorf("%s (%s) is missing from Kinds()", name.Name, lit.Value)
				}
			}
			return true
		})
	}
}

func TestCommandFor_ServerNamedKinds(t *testing.T) {
	t.Parallel()
	for kind, words := range map[string]string{
		KindWebhookRejected:  "apps git-source rotate-secret",
		KindBranchDeleted:    "apps git-source get",
		"stack_sync_failed":  "stack sync refresh",
		"stack_sync_pending": "stack sync status",
		"log_drain_failing":  "apps log-drain get",
	} {
		items := []Item{{Kind: kind, Subject: "web"}, {Kind: kind, Subject: "-rf"}}
		FillCommands(items)
		if want := " " + words + " web"; !strings.HasSuffix(items[0].Command, want) {
			t.Errorf("%s: command %q, want suffix %q", kind, items[0].Command, want)
		}
		if items[1].Command != "" {
			t.Errorf("%s: unsafe subject got %q", kind, items[1].Command)
		}
	}
}

func TestCommandFor_OneCallKinds(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{
		KindBuildQueuePaused, KindPluginDown, KindStatusWebhookPaused, KindNotificationChannelFailing, KindExternalAppDown,
	} {
		got := commandFor(Item{ID: kind + ":x", Kind: kind, Subject: "x"})
		if !strings.HasSuffix(got, " attention fix "+kind+":x") {
			t.Errorf("%s: command %q", kind, got)
		}
	}
	params := map[string]string{"database": "pg", "schedule_id": "s1", "reason": "access"}
	item := Item{ID: KindSQLSchedulePaused + ":s1", Kind: KindSQLSchedulePaused, Subject: "pg", Params: params}
	if got := commandFor(item); !strings.HasSuffix(got, " attention fix sql_schedule_paused:s1") {
		t.Errorf("paused schedule: command %q", got)
	}
	params["reason"] = "unsure"
	if got := commandFor(item); !strings.HasSuffix(got, " databases sql-schedules runs pg s1") {
		t.Errorf("unsure schedule: command %q", got)
	}
}

func TestCommandFor_HostPressureSwap(t *testing.T) {
	t.Parallel()
	it := Item{ID: KindHostPressure + ":host", Kind: KindHostPressure, Subject: "host"}
	if got := commandFor(it); !strings.HasSuffix(got, " status") {
		t.Errorf("with swap: command %q", got)
	}
	it.Params = map[string]string{"no_swap": "true"}
	if got := commandFor(it); !strings.HasSuffix(got, " attention fix host_pressure:host") {
		t.Errorf("no swap: command %q", got)
	}
}
