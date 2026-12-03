package dbrotate

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestDocumentDBDriverChangesPasswordWithoutArgv(t *testing.T) {
	drv, ok := DriverFor(store.EngineDocumentDB)
	if !ok {
		t.Fatal("documentdb must support rotation")
	}
	ex := &stdinCapture{out: "LR_OK\n"}
	if err := drv.Set(context.Background(), ex, "c", "main", "oldpw", "newpw"); err != nil {
		t.Fatal(err)
	}
	if argv := strings.Join(ex.cmd, " "); strings.Contains(argv, "oldpw") || strings.Contains(argv, "newpw") || !strings.Contains(argv, "--nodb") {
		t.Fatalf("argv = %q", argv)
	}
	first, script, _ := strings.Cut(ex.stdin, "\n")
	if first != "oldpw" || !strings.Contains(script, `changeUserPassword("main", "newpw")`) || !strings.Contains(script, ":10260/admin") {
		t.Fatalf("stdin = %q", ex.stdin)
	}
	if strings.Contains(script, "createUser") || strings.Contains(script, "oldpw") {
		t.Fatalf("script = %q", script)
	}
	ex.out = "LR_FAIL\n"
	if err := drv.Verify(context.Background(), ex, "c", "main", "newpw"); err == nil {
		t.Fatal("a refused login must fail verification")
	}
}

type stdinCapture struct {
	out, stdin string
	cmd        []string
}

func (r *stdinCapture) ExecWithInput(_ context.Context, _ string, cmd []string, stdin io.Reader) (io.ReadCloser, error) {
	raw, err := io.ReadAll(stdin)
	r.cmd, r.stdin = cmd, string(raw)
	return io.NopCloser(strings.NewReader(r.out)), err
}
