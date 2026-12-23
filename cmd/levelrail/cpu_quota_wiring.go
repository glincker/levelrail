package main

import (
	"time"

	"github.com/glincker/levelrail/internal/agent"
)

// nodeLacksCPUQuota reads a remote node's last onboarding report.
func nodeLacksCPUQuota(reports *agent.OnboardingStore) func(string) bool {
	return func(nodeID string) bool {
		if reports == nil {
			return false
		}
		st, ok := reports.Get(nodeID)
		return ok && !st.Stale(time.Now()) && st.Report.Facts.Docker != nil && !st.Report.Facts.Docker.CPUQuota
	}
}
