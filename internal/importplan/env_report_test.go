package importplan

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/envrules/contract"
)

// The dotenv parser must accept and refuse the same keys as every other writer.
func TestParseEnvFileReportFollowsSharedFixture(t *testing.T) {
	contract.Run(t, 15, func(c contract.Case) (bool, bool) {
		if !c.DefaultPolicyOnly() || c.Options.Secret || len(c.Set) != 1 || len(c.Existing.Names) > 0 || len(c.Existing.Plain) > 0 || c.Options.ExistingUnknown {
			return false, true
		}
		for k, v := range c.Set {
			if k == "" || v == "" || strings.ContainsAny(k, "=\n\r \t#") || strings.ContainsAny(v, "\n\r\"'#") || strings.TrimSpace(k) != k {
				return false, true
			}
			vars, rep := ParseEnvFileReport(k+"="+v, ".env")
			return len(rep.Rejected) > 0 && len(vars) == 0, false
		}
		return false, true
	})
}

func TestParseEnvFileReportNamesRejectedLines(t *testing.T) {
	vars, rep := ParseEnvFileReport("OK=1\n1BAD=x\nnot a line\nLEVELRAIL_X=y\n", ".env")
	if len(vars) != 1 || len(rep.Accepted) != 1 || len(rep.Rejected) != 3 {
		t.Fatalf("vars=%d report=%+v", len(vars), rep)
	}
}

func TestParseEnvFileReportKeepsLinesAfterAnOverLongOne(t *testing.T) {
	long := strings.Repeat("s", 1024*1024+1)
	vars, rep := ParseEnvFileReport("A=1\nBIG="+long+"\nB=2\n", ".env")
	if len(vars) != 2 || vars[0].Key != "A" || vars[1].Key != "B" {
		t.Fatalf("vars=%d", len(vars))
	}
	if len(rep.Rejected) != 1 || rep.Rejected[0].Key != "BIG" || rep.Rejected[0].Code != "line_too_long" || strings.Contains(rep.Rejected[0].Reason, "sss") {
		t.Fatalf("rejected=%d", len(rep.Rejected))
	}
	if _, rep := ParseEnvFileReport(long, ".env"); len(rep.Rejected) != 1 || rep.Rejected[0].Key != "" {
		t.Fatal("a line with no name must not be echoed")
	}
}
