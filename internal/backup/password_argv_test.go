package backup

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A password on a client's command line is readable in the process list.
var passwordArgv = regexp.MustCompile(`\s-p\\?["']?\$|--password(\s|=|\\?["'])`)

func TestNoEngineCommandPassesThePasswordAsAnArgument(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("list sources: %v", err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f) //nolint:gosec // source files of this package
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			if passwordArgv.MatchString(line) {
				t.Errorf("%s:%d passes a password as an argument", f, i+1)
			}
		}
	}
}

func TestPasswordArgvPatternCatchesTheOldForms(t *testing.T) {
	for _, bad := range []string{
		`mysql -uroot -p"$MYSQL_ROOT_PASSWORD"`,
		`"$C" -uroot -p"$P" "$DB"`,
		`clickhouse-client --password "$CLICKHOUSE_PASSWORD"`,
	} {
		if !passwordArgv.MatchString(bad) {
			t.Errorf("pattern misses %q", bad)
		}
	}
	if passwordArgv.MatchString(`psql --no-password; mkdir -p "$d"`) {
		t.Error("pattern flags a harmless command")
	}
}
