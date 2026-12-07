package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
)

var initClockRe = regexp.MustCompile(`(?m)^init \S+ @[\d.]+ ms, ([\d.]+) ms clock`)

// Package init runs before every command, so its total clock is the floor of
// CLI start-up; the budget catches a new init-time registry or table.
func TestCLIInitClockWithinBudget(t *testing.T) {
	budget := 40.0
	if v := os.Getenv("APP_CLI_INIT_BUDGET_MS"); v != "" {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			t.Fatalf("APP_CLI_INIT_BUDGET_MS: %v", err)
		}
		budget = f
	}
	bin := filepath.Join(t.TempDir(), "levelrail-cli-init")
	build := exec.Command("go", "build", "-o", bin, ".") //nolint:gosec // fixed args, temp output path
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	// Best of several starts: one cold sample on a shared runner can read double the real cost.
	total := initClock(t, bin)
	for i := 1; i < initClockSamples; i++ {
		total = min(total, initClock(t, bin))
	}
	t.Logf("total init clock %.1f ms (budget %.0f ms)", total, budget)
	if total > budget {
		t.Fatalf("package init took %.1f ms, over the %.0f ms budget; find it with GODEBUG=inittrace=1", total, budget)
	}
}

const initClockSamples = 15

func initClock(t *testing.T, bin string) float64 {
	t.Helper()
	cmd := exec.Command(bin, "version") //nolint:gosec // binary built by this test
	cmd.Env = append(os.Environ(), "GODEBUG=inittrace=1")
	out, _ := cmd.CombinedOutput()
	var total float64
	for _, m := range initClockRe.FindAllStringSubmatch(string(out), -1) {
		f, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			t.Fatal(err)
		}
		total += f
	}
	if total == 0 {
		t.Fatalf("no init trace lines parsed:\n%s", out)
	}
	return total
}
