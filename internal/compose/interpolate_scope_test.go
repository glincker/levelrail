package compose

import (
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

// Breaks when healthcheck.test takes a variable, or a shell field loses a bare $VAR.
func TestBareVarInterpolatesButNotHealthcheck(t *testing.T) {
	t.Parallel()
	f := resolveWithVars(t, `
services:
  a:
    image: nginx:$TAG
    user: $OWNER
    command: ["serve", "$OWNER", "${OWNER}", "$$OWNER", "${NOPE:-$OWNER}"]
    entrypoint: ["$OWNER"]
    healthcheck:
      test: ["CMD", "probe", "$OWNER", "${TAG}", "$$OWNER"]
`, map[string]string{"OWNER": "ops", "TAG": "1"})
	svc := f.Services["a"]
	got := slices.Concat([]string{svc.Image, svc.User}, []string(svc.Command), []string(svc.Entrypoint), []string(svc.Healthcheck.Test))
	want := []string{"nginx:1", "ops", "serve", "$OWNER", "ops", "$OWNER", "$OWNER", "$OWNER", "CMD", "probe", "$OWNER", "${TAG}", "$OWNER"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	if refs := VarRefs("$A ${B:-$C} $$D $SERVICE_X_Y $1"); !slices.Equal(refs, []string{"A", "B", "C"}) {
		t.Fatalf("refs = %q", refs)
	}
}

// Breaks when an exported "$" is read back as a variable.
func TestExportEscapesScalarsAndEnv(t *testing.T) {
	t.Parallel()
	out, err := FromDesiredServices("app", []store.DesiredService{{
		Name: "app-a", Image: "nginx", User: "a$b", WorkingDir: "/srv/$x", Env: map[string]string{"K": "p$q"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	f := resolveWithVars(t, out, map[string]string{"b": "B", "x": "X", "q": "Q"})
	svc := f.Services["a"]
	got := []string{svc.User, svc.WorkingDir, svc.Environment["K"]}
	if want := []string{"a$b", "/srv/$x", "p$q"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// Breaks when the TCP warning quotes the command.
func TestHealthcheckTCPWarningOmitsCommand(t *testing.T) {
	t.Parallel()
	f := resolveWithVars(t, "services:\n  b:\n    image: x:1\n    healthcheck:\n      test: [\"CMD-SHELL\", \"echo hi < /dev/tcp/127.0.0.1/80\"]\n", nil)
	_, warnings, err := ToDesiredServices("app", f)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(warnings, "\n")
	if !strings.Contains(all, `service "b": healthcheck is a bare TCP connect check`) || strings.Contains(all, "127.0.0.1") {
		t.Errorf("warnings = %q", all)
	}
}
