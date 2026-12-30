package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/fixit"
	"github.com/glincker/levelrail/internal/hostpressure"
	"github.com/glincker/levelrail/internal/hostswap"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/kit/diskspace"
)

const (
	eventHostPressure = "host.pressure"
	docsHostPressure  = "/host-pressure"
)

// SetHostPressure enables the host pressure doctor rows, attention item and event.
func (rt *Router) SetHostPressure(g *hostpressure.Guard) {
	rt.hostPressure = g
	g.OnChange = func(st hostpressure.Status) {
		tops := make([]map[string]any, 0, len(st.TopConsumers))
		for _, c := range st.TopConsumers {
			tops = append(tops, map[string]any{"name": c.Name, "mem_bytes": c.MemBytes})
		}
		rt.EmitEvent(eventHostPressure, map[string]any{
			"state": string(st.State), "reasons": st.Reasons, "top_consumers": tops, "actions": st.Actions,
		})
	}
}

func topConsumerText(st hostpressure.Status) string {
	if len(st.TopConsumers) == 0 {
		return ""
	}
	parts := make([]string, 0, len(st.TopConsumers))
	for _, c := range st.TopConsumers {
		parts = append(parts, fmt.Sprintf("%s %s", c.Name, humanBytes(c.MemBytes)))
	}
	return "Top memory users: " + strings.Join(parts, ", ") + ". "
}

func (rt *Router) doctorCheckHostPressure(context.Context) doctorCheckResource {
	const code, name = "host_pressure", "Host pressure"
	if rt.hostPressure == nil {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusUnknown, Message: "Host pressure sampling is not running."}
	}
	st := rt.hostPressure.Status()
	if st.Source == "unavailable" {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusUnknown, Message: "This host does not report memory or pressure data."}
	}
	switch st.State {
	case hostpressure.StateCritical, hostpressure.StateWarn:
		status, word := doctorStatusWarn, "warm"
		if st.State == hostpressure.StateCritical {
			status, word = doctorStatusFail, "critical"
		}
		return doctorCheckResource{
			Code: code, Name: name, Status: status,
			Message:  fmt.Sprintf("Host pressure is %s (%s). %sNew builds %s.", word, strings.Join(st.Reasons, ", "), topConsumerText(st), shedPhrase(st.State)),
			Fix:      strings.Join(st.Actions, "; "),
			DocsPath: docsHostPressure,
		}
	}
	return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: fmt.Sprintf("CPU and memory pressure are normal (read from %s).", st.Source)}
}

func shedPhrase(s hostpressure.State) string {
	if s == hostpressure.StateCritical {
		return "wait until it recovers"
	}
	return "run one at a time"
}

func (rt *Router) doctorCheckNoSwap(context.Context) doctorCheckResource {
	const code, name = "host_swap", "Swap"
	if rt.hostPressure == nil {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusUnknown, Message: "Host pressure sampling is not running."}
	}
	st := rt.hostPressure.Status()
	host := hostswap.Read("")
	detail := ""
	if host.Supported {
		detail = " (" + host.Summary() + ")"
	}
	// The pressure sample can trail a swapfile that was just added.
	if st.NoSwap && host.SwapBytes == 0 {
		return doctorCheckResource{
			Code: code, Name: name, Status: doctorStatusWarn,
			Message:  fmt.Sprintf("No swap is configured and the host has %s of RAM. A memory spike can make the kernel kill processes, including the control plane.%s", humanBytes(st.Sample.MemTotal), detail),
			Fix:      "Press Fix on this check to see the size and undo steps, then create the swapfile. Where the server cannot do it (Docker, not root), it shows the command to run on the host.",
			DocsPath: docsHostPressure,
		}
	}
	return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: "Swap is configured, or the host has enough RAM to run without it." + detail}
}

// swapDiskDir is the filesystem hostswap.DefaultPath lives on.
const swapDiskDir = "/"

func (rt *Router) swapFix(hostFn func() fixit.HostEnv) fixit.Fix {
	return fixit.SwapFix(fixit.SwapDeps{
		Host: hostFn,
		Needed: func() bool {
			// Live swap state, so the re-check after an apply does not wait for the next sample.
			return rt.hostPressure != nil && rt.hostPressure.Status().NoSwap && hostswap.Read("").SwapBytes == 0
		},
		Plan: func(ctx context.Context) (hostswap.Plan, error) {
			st := hostswap.Read("")
			free, err := diskspace.Free(swapDiskDir)
			if err != nil {
				return hostswap.Plan{}, fmt.Errorf("read free disk space: %w", err)
			}
			setting := rt.runtimeSettings.Int(ctx, runtimesettings.KeyHostSwapSizeMB)
			return hostswap.BuildPlan(st, hostswap.DefaultPath, hostswap.SizeMB(setting, st.RAMBytes), free, hostswap.FstabPath)
		},
		Apply: func(ctx context.Context, p hostswap.Plan) error {
			// A closed client must not stop the steps halfway.
			return hostswap.Apply(context.WithoutCancel(ctx), p, hostswap.FstabPath)
		},
		Command: "sudo " + brand.DefaultClientCommand() + " swap --apply",
	})
}

// hostPressureAttentionItems raises one item while the host is warm or critical.
func (rt *Router) hostPressureAttentionItems(r *http.Request, abilities []string) []attention.Item {
	if rt.hostPressure == nil || !rt.isInstanceAdmin(r, abilities) {
		return nil
	}
	st := rt.hostPressure.Status()
	if st.State == hostpressure.StateOK {
		return nil
	}
	sev := attention.Warning
	if st.State == hostpressure.StateCritical {
		sev = attention.Critical
	}
	detail := fmt.Sprintf("%s. %s%s", strings.Join(st.Reasons, ", "), topConsumerText(st), strings.Join(st.Actions, "; "))
	params := map[string]string{"state": string(st.State)}
	// The pressure sample can trail a swapfile that was just added.
	if st.NoSwap && hostswap.Read("").SwapBytes == 0 {
		params["no_swap"] = "true"
	}
	return []attention.Item{feedItem(sev, attention.KindHostPressure, "host", detail, params)}
}
