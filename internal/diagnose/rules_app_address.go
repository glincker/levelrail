package diagnose

import (
	"fmt"
	"strconv"
	"strings"
)

// AddressFact is one variable already known to call a wrong address.
type AddressFact struct {
	Key  string
	Host string
	Port int
}

// ApplyAppAddress adds the variable behind a failed call to res. It runs after
// the decider, whose contract does not carry these facts.
func ApplyAppAddress(res Result, in Input) Result {
	// ref: d2290510904c
	c := appAddressCause(in, in.lines())
	if c == nil {
		return res
	}
	n := 0
	for _, old := range res.Causes {
		n += len(old.Fixes)
	}
	c.Fixes[0].N = n + 1
	if len(res.Causes) == 0 {
		res.Explanation, res.Suggestion, res.Confidence = c.Explanation, c.Fixes[0].Label, c.Confidence
		res.MatchedSignals = append(res.MatchedSignals, c.Evidence...)
	}
	res.Causes = append(res.Causes, *c)
	return res
}

// appAddressCause leaves database targets to ruleDependency, so nothing is reported twice.
func appAddressCause(in Input, lines []line) *Cause {
	if len(in.Facts.Addresses) == 0 || in.Facts.BuildFailed {
		return nil
	}
	for _, l := range lines {
		if l.source != "logs" {
			continue
		}
		if _, database := parseDependency(in, l); database {
			continue
		}
		for _, d := range dependencyRes {
			m := d.re.FindStringSubmatch(l.text)
			if m == nil {
				continue
			}
			host, port := strings.ToLower(strings.Trim(m[1], "[]")), 0
			if len(m) > 2 {
				port, _ = strconv.Atoi(m[2])
			}
			for _, a := range in.Facts.Addresses {
				// A loopback address is logged as the IP it resolved to.
				if a.Port != 0 && port != 0 && a.Port != port || a.Host != host && (!isLoopback(a.Host) || !isLoopback(host)) {
					continue
				}
				return &Cause{
					Code:        CauseAppAddress,
					Title:       "A variable calls a wrong address",
					Explanation: fmt.Sprintf("A call failed and %s points at %s:%d, which does not reach an app.", a.Key, a.Host, a.Port),
					Confidence:  ConfidenceHigh,
					Evidence:    []Signal{evidence(l)},
					Fixes: []Fix{{
						Label:   "Fix the address in " + a.Key,
						Kind:    FixManual,
						Changes: []Change{{Field: "env." + a.Key}},
						Hint:    "Open the app's Environment tab and use Fix under Connections, or run apps addresses " + in.ServiceName + " --fix.",
					}},
				}
			}
		}
	}
	return nil
}
