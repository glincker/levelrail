package dbviewer

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

// readerStub answers the probe with probe and records every command and stdin.
type readerStub struct {
	probe  string
	cmds   [][]string
	inputs []string
}

func (s *readerStub) ExecWithInput(_ context.Context, _ string, cmd []string, stdin io.Reader) (io.ReadCloser, error) {
	in, _ := io.ReadAll(stdin)
	s.cmds, s.inputs = append(s.cmds, cmd), append(s.inputs, string(in))
	return io.NopCloser(strings.NewReader(s.probe)), nil
}

var readerTestLimits = Limits{Timeout: 15 * time.Second, MaxRows: 100, MaxBytes: 4096, MaxMemoryBytes: 1 << 24}

func readerProbeOutput(extra ...string) string {
	// The server prints float settings with a trailing dot.
	settings := strings.Replace(clickhouseReaderSettings(readerTestLimits), "= 15 MIN 1 MAX 15", "= 15. MIN 1. MAX 15.", 1)
	lines := append([]string{"CREATE USER " + ExplorerRole + " IDENTIFIED WITH sha256_password HOST LOCAL SETTINGS PROFILE `" + clickhouseReaderMarker + "`, " + settings}, clickhouseReaderGrants...)
	return strings.Join(append(append(lines, extra...), clickhouseLoginOK), "\n") + "\n"
}

func TestClickHouseReader_Ensure(t *testing.T) {
	const password = "reader-test-value"
	foreign := "CREATE USER " + ExplorerRole + " IDENTIFIED WITH sha256_password\nGRANT SELECT ON *.* TO " + ExplorerRole + "\n"
	unmarked := strings.Replace(readerProbeOutput(), "PROFILE `"+clickhouseReaderMarker+"`, ", "", 1)
	tests := []struct {
		name    string
		probe   string
		changed bool
		create  string
		err     error
	}{
		{name: "already right", probe: readerProbeOutput()},
		{name: "missing", changed: true, create: "CREATE USER " + ExplorerRole},
		{name: "extra grant", probe: readerProbeOutput("GRANT URL ON *.* TO " + ExplorerRole), changed: true},
		{name: "extra role", probe: readerProbeOutput("GRANT admin TO " + ExplorerRole), changed: true},
		{name: "open host", probe: strings.Replace(readerProbeOutput(), "HOST LOCAL ", "", 1), changed: true},
		{name: "looser limit", probe: strings.Replace(readerProbeOutput(), "MAX 4096", "MAX 8192", 1), changed: true},
		{name: "our password drifted", probe: strings.Replace(readerProbeOutput(), clickhouseLoginOK, "", 1), changed: true},
		{name: "marker lost but password ours", probe: unmarked, changed: true},
		{name: "someone else's user", probe: foreign, err: ErrClickHouseForeignUser},
		{name: "someone else's passwordless user", probe: "CREATE USER " + ExplorerRole + "\n" + clickhouseLoginOK + "\n", err: ErrClickHouseForeignUser},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stub := &readerStub{probe: tt.probe}
			changed, err := EnsureClickHouseReader(context.Background(), stub, "c", password, readerTestLimits)
			if !errors.Is(err, tt.err) || changed != tt.changed {
				t.Fatalf("changed = %v err = %v, want %v %v", changed, err, tt.changed, tt.err)
			}
			if want := 1; !tt.changed && len(stub.cmds) != want {
				t.Fatalf("execs = %d, want only the probe", len(stub.cmds))
			}
			for _, cmd := range stub.cmds {
				if strings.Contains(strings.Join(cmd, " "), password) {
					t.Fatal("password must never be an argument")
				}
			}
			if !changed {
				return
			}
			sql := stub.inputs[len(stub.inputs)-1]
			if strings.Contains(sql, password) {
				t.Fatal("only the password hash may be sent as SQL")
			}
			if tt.create != "" && !strings.Contains(sql, tt.create) {
				t.Fatalf("an absent user must not be created with OR REPLACE: %s", sql)
			}
		})
	}
}

func TestClickHouseReader_NoAdminFallback(t *testing.T) {
	stub := &readerStub{}
	tg := Target{Exec: stub, ContainerID: "c", Dialect: DialectClickHouse}
	if _, err := tg.RunTrusted(context.Background(), "select 1"); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("err = %v, want ErrNotAllowed", err)
	}
	if len(stub.cmds) != 0 {
		t.Fatalf("nothing may run without the reader login: %v", stub.cmds)
	}
	tg.ReaderPassword = "reader-test-value"
	if _, err := tg.RunTrusted(context.Background(), "select 1"); err != nil {
		t.Fatal(err)
	}
	script := strings.Join(stub.cmds[0], " ")
	if !strings.Contains(script, "--user "+ExplorerRole) || strings.Contains(script, tg.ReaderPassword) || strings.Contains(script, "$CLICKHOUSE_USER") {
		t.Fatalf("cmd = %s", script)
	}
	if !strings.HasPrefix(stub.inputs[0], tg.ReaderPassword+"\n") {
		t.Fatal("password must be the first stdin line")
	}
}
