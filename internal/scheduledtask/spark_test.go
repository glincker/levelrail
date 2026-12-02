package scheduledtask

import (
	"strings"
	"testing"
)

func TestSparkSubmitPlan(t *testing.T) {
	d := SparkDefaults{MemoryLimitMB: 1024, DriverPercent: 60, TimeoutSecs: 3600}
	plan, err := SparkSubmit{Application: "/opt/spark/work-dir/jobs/wc.py", Args: []string{"--n", "3"}}.Plan("wc", 0, 0, d)
	if err != nil {
		t.Fatal(err)
	}
	if plan.MemoryLimitMB != 1024 || plan.TimeoutSecs != 3600 {
		t.Fatalf("defaults not applied: %+v", plan)
	}
	joined := strings.Join(plan.Command[3:], " ")
	want := "spark-log /opt/spark/work-dir/logs wc /opt/spark/bin/spark-submit --master local[2] --driver-memory 614m /opt/spark/work-dir/jobs/wc.py --n 3"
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
