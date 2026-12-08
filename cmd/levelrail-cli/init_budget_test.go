package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
	"time"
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
	// Wall time, and other packages' tests share the CPU: keep the best start across a window,
	// so one busy stretch cannot fail it. A real regression never gets under budget.
	total := initClock(t, bin)
	for deadline := time.Now().Add(initClockWindow); total > budget && time.Now().Before(deadline); {
		time.Sleep(initClockPause)
		total = min(total, initClock(t, bin))
	}
	t.Logf("total init clock %.1f ms (budget %.0f ms)", total, budget)
	if total > budget {
		t.Fatalf("package init took %.1f ms, over the %.0f ms budget; find it with GODEBUG=inittrace=1", total, budget)
	}
}

const (
	initClockWindow = 90 * time.Second
	initClockPause  = 500 * time.Millisecond
)

func initClock(t *testing.T, bin string) float64 {
	t.Helper()
	cmd := exec.Command(bin, "version") //nolint:gosec // binary built by this test
	// No GC and one P: a collection during init stalls on preempted threads and inflates the clock.
	cmd.Env = append(os.Environ(), "GODEBUG=inittrace=1", "GOGC=off", "GOMAXPROCS=1")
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
