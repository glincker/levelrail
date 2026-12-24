package main

import (
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/docker"
)

// nodeCPULimitSupport reads a remote node's last onboarding report.
func nodeCPULimitSupport(reports *agent.OnboardingStore) func(string) docker.CPULimitSupport {
	return func(nodeID string) docker.CPULimitSupport {
		if reports == nil {
			return docker.CPULimitUnknown
		}
		st, ok := reports.Get(nodeID)
		if !ok || st.Stale(time.Now()) || st.Report.Facts.Docker == nil {
			return docker.CPULimitUnknown
		}
		return docker.CPULimitSupportOf(st.Report.Facts.Docker.CPUQuota, !st.Report.Facts.Docker.NoCPUShares)
	}
}
