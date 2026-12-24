package domaindoctor

import (
	"context"
	"testing"
)

func TestLocalHostIsNeverARecordTarget(t *testing.T) {
	for _, host := range []string{"localhost", "127.0.0.1", "::1", "0.0.0.0", "::"} {
		if got := PlanRecords("app.example.com", []string{host}, host); got != nil {
			t.Errorf("PlanRecords(%q) = %v, want none", host, got)
		}
	}
}

func TestCheckAppSaysDockerIsNotReachable(t *testing.T) {
	rn := &run{facts: Facts{App: "web", AppState: AppFacts{Known: true, DockerDown: true, Detail: "raw"}}}
	c := rn.checkApp(context.Background())
	rn.explain(&c)
	if c.State != StateFail || c.Title != "Docker is not reachable" || c.Detail != "raw" {
		t.Errorf("check = %+v", c)
	}
}
