package diagnose

// Causes that come from outside the app.
const (
	CauseKernelFault    = "KERNEL_FAULT"
	CauseProviderOutage = "PROVIDER_OUTAGE"
)

// hostCauses add to whatever the app's own signals say, so they never replace the crash fallback.
func hostCauses(in Input) []Cause {
	// ref: 9d453480472c
	var out []Cause
	if f := truncate(in.Facts.KernelFault); f != "" && in.Facts.HasExit {
		out = append(out, Cause{
			Code:        CauseKernelFault,
			Title:       "The server's kernel reported a fault when the app stopped",
			Explanation: f,
			Confidence:  ConfidenceMedium,
			Evidence:    []Signal{{Source: "kernel_log", Excerpt: f}},
			Fixes:       []Fix{{Label: "Check the server's kernel events and disks", Kind: FixManual, Hint: "Open the server's kernel events"}},
		})
	}
	if p := truncate(in.Facts.ProviderOutage); p != "" && in.Attempt != nil && in.Attempt.Status == "failed" {
		out = append(out, Cause{
			Code:        CauseProviderOutage,
			Title:       "A connected provider reports a problem",
			Explanation: p,
			Confidence:  ConfidenceMedium,
			Evidence:    []Signal{{Source: "provider_status", Excerpt: p}},
			Fixes:       []Fix{{Label: "Retry once the provider recovers", Kind: FixManual, Hint: "Check the provider's status page"}},
		})
	}
	return out
}
