package scheduledtask

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSparkSubmitPlan(t *testing.T) {
	d := SparkDefaults{MemoryLimitMB: 1024, DriverPercent: 60, TimeoutSecs: 3600, LogRetentionDays: 14}
	plan, err := SparkSubmit{Application: "/opt/spark/work-dir/jobs/wc.py", Args: []string{"--n", "3"}}.Plan("wc", 0, 0, d)
	if err != nil {
		t.Fatal(err)
	}
	if plan.MemoryLimitMB != 1024 || plan.TimeoutSecs != 3600 {
		t.Fatalf("defaults not applied: %+v", plan)
	}
	joined := strings.Join(plan.Command[3:], " ")
	want := "spark-log /opt/spark/work-dir/logs wc 14 /opt/spark/bin/spark-submit --master local[2] --driver-memory 614m /opt/spark/work-dir/jobs/wc.py --n 3"
	if joined != want {
		t.Fatalf("command line = %q, want %q", joined, want)
	}
	plan, _ = SparkSubmit{Application: "/a.py"}.Plan("", 2048, 90, d)
	if plan.MemoryLimitMB != 2048 || plan.TimeoutSecs != 90 {
		t.Fatalf("explicit values lost: %+v", plan)
	}
	for _, bad := range []SparkSubmit{{}, {Application: "-x"}, {Application: "/a.py", Master: "spark://h:7077"}, {Application: "/a.py", LogDir: "/x/../y"}} {
		if _, err := bad.Plan("", 0, 0, d); err == nil {
			t.Fatalf("expected error for %+v", bad)
		}
	}
}

func TestSparkLogPrune(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	old := time.Now().Add(-40 * 24 * time.Hour)
	mk := func(path string, aged bool) {
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if aged {
			if err := os.Chtimes(path, old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	oldLog := filepath.Join(dir, "wc-20200101T000000Z.log")
	otherJob := filepath.Join(dir, "other-20200101T000000Z.log")
	odd := filepath.Join(dir, "wc-notes.log")
	target := filepath.Join(outside, "victim.log")
	link := filepath.Join(dir, "wc-20200102T000000Z.log")
	mk(oldLog, true)
	mk(otherJob, true)
	mk(odd, true)
	mk(target, true)
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(sub, "wc-20200101T000000Z.log")
	mk(nested, true)

	plan, err := SparkSubmit{Application: "/a.py", LogDir: dir}.Plan("wc", 0, 0, SparkDefaults{MemoryLimitMB: 512, DriverPercent: 50, LogRetentionDays: 7})
	if err != nil {
		t.Fatal(err)
	}
	// Replace spark-submit with a no-op so only the log script runs.
	cmd := append([]string{}, plan.Command...)
	cmd[7] = "true"
	cmd = cmd[:8]
	out, err := exec.Command(cmd[0], cmd[1:]...).CombinedOutput() //nolint:gosec // runs the fixed preset script
	if err != nil {
		t.Fatalf("script: %v %s", err, out)
	}
	for _, gone := range []string{oldLog} {
		if _, err := os.Lstat(gone); !os.IsNotExist(err) {
			t.Fatalf("%s should be pruned", gone)
		}
	}
	for _, kept := range []string{otherJob, odd, target, nested, link} {
		if _, err := os.Lstat(kept); err != nil {
			t.Fatalf("%s must stay: %v", kept, err)
		}
	}
	logs, _ := filepath.Glob(filepath.Join(dir, "wc-2*.log"))
	fresh := 0
	for _, l := range logs {
		if l != link {
			fresh++
		}
	}
	if fresh != 1 {
		t.Fatalf("newest log must be kept, got %v", logs)
	}
	if got := SparkDriverLogPath("driver log: /d/wc-1.log\nrest"); got != "/d/wc-1.log" {
		t.Fatalf("driver log path = %q", got)
	}
	if SparkDriverLogPath("hello\ndriver log: /x.log") != "" {
		t.Fatal("only the first line counts")
	}
}
