package dbmask

import (
	"context"
	"io"
	"strings"
	"testing"
)

type recordExec struct{ cmd []string }

func (r *recordExec) ExecWithInput(_ context.Context, _ string, cmd []string, _ io.Reader) (io.ReadCloser, error) {
	r.cmd = cmd
	return io.NopCloser(strings.NewReader("")), nil
}

func TestContainerIgnoresServerStatementTimeout(t *testing.T) {
	rec := &recordExec{}
	if _, err := (Container{Runtime: rec}).SQL(context.Background(), "pg", "SELECT 1"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(rec.cmd, " "), `PGOPTIONS="-c statement_timeout=0" exec psql`) {
		t.Fatalf("cmd = %v", rec.cmd)
	}
}
