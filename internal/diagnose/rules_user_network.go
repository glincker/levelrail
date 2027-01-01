package diagnose

import "strings"

// The reconciler's condition reason and the text of docker.ErrUserNetworkRefused.
const (
	networkFailedReason = "EnsureNetworkFailed"
	networkRefusedText  = "network refused"
)

func ruleUserNetworkRefused(in Input, _ []line) *Cause {
	// ref: a1aea4556e42
	for _, c := range in.Conditions {
		if c.Status != "False" || c.Reason != networkFailedReason || !strings.Contains(strings.ToLower(c.Message), networkRefusedText) {
			continue
		}
		ev := evidence(line{"condition:" + c.Type + "." + c.Reason, c.Message})
		ev.At = c.At
		return &Cause{
			Code:        CauseNetworkRefused,
			Title:       "A declared network was refused",
			Explanation: "The release is blocked because the node refused a network the app declares: " + ev.Excerpt,
			Confidence:  ConfidenceHigh,
			Evidence:    []Signal{ev},
			Fixes: []Fix{{
				Label: "Pick another subnet or address",
				Kind:  FixManual,
				Hint:  "Change the subnet or ipv4_address under networks in the compose file to one that nothing else uses, then deploy again.",
			}},
		}
	}
	return nil
}
