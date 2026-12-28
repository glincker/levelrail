package api

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/diagnose"
	"github.com/glincker/levelrail/internal/iac"
)

const (
	allowHostEnv     = "env"
	allowHostRepoFix = "repo_fix"
	allowHostManual  = "manual"
	allowHostNone    = "none"
)

var allowHostVariables = []string{"DJANGO_ALLOWED_HOSTS", "ALLOWED_HOSTS"}

type allowHostResource struct {
	Host      string `json:"host,omitempty"`
	Framework string `json:"framework,omitempty"`
	Action    string `json:"action"`
	Variable  string `json:"variable,omitempty"`
	Value     string `json:"value,omitempty"`
	DeployID  string `json:"deploy_id,omitempty"`
	Applied   bool   `json:"applied,omitempty"`
}

// appendHost adds host to a list, keeping the separator the list already uses.
func appendHost(list, host string) (string, bool) {
	// ref: 48867b1c2943
	list = strings.TrimSpace(list)
	items := strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == ' ' })
	if slices.Contains(items, host) || slices.Contains(items, "*") {
		return list, false
	}
	switch {
	case list == "":
		return host, true
	case !strings.Contains(list, ",") && strings.Contains(list, " "):
		return list + " " + host, true
	}
	return strings.TrimRight(list, ",") + "," + host, true
}

// allowHostPlan reads the refused host from the latest deploy's diagnosis.
func (rt *Router) allowHostPlan(w http.ResponseWriter, r *http.Request) (allowHostResource, map[string]string, bool) {
	ctx := r.Context()
	out := allowHostResource{Action: allowHostNone}
	svc, ok := rt.repairApp(w, r)
	if !ok {
		return out, nil, false
	}
	fail := func(err error) (allowHostResource, map[string]string, bool) {
		rt.internalError(w, "api: allow host: diagnose failed", err, slog.String("name", svc.Name))
		return out, nil, false
	}
	attempt, err := rt.resolveDiagnosisAttempt(ctx, svc.Name, "")
	if err != nil {
		return fail(err)
	}
	if attempt == nil {
		return out, svc.Env, true
	}
	in, _, err := rt.diagnosisInput(ctx, svc, attempt)
	if err != nil {
		return fail(err)
	}
	for _, c := range core.Diagnose(ctx, in).Causes {
		if c.Code == diagnose.CauseHostRejected && len(c.Evidence) > 0 {
			out.Framework, out.Host, _ = diagnose.RejectedHost(c.Evidence[0].Excerpt, rt.appOwnHosts(ctx, svc))
		}
	}
	// Vite already has a one-click fix in the diagnosis itself.
	if out.Host == "" || out.Framework == "vite" {
		return out, svc.Env, true
	}
	out.DeployID, out.Action = attempt.ID, allowHostManual
	for _, name := range allowHostVariables {
		if current, set := svc.Env[name]; set {
			value, changed := appendHost(current, out.Host)
			if changed {
				out.Action, out.Variable, out.Value = allowHostEnv, name, value
			}
			return out, svc.Env, true
		}
	}
	if _, err := rt.gitSources.GetGitSource(ctx, svc.Name); err == nil {
		out.Action = allowHostRepoFix
	}
	return out, svc.Env, true
}

// handleGetAllowHost handles GET /api/v1/apps/{name}/allow-host.
func (rt *Router) handleGetAllowHost(w http.ResponseWriter, r *http.Request) {
	out, _, ok := rt.allowHostPlan(w, r)
	if ok {
		writeJSON(w, http.StatusOK, out)
	}
}

// handleApplyAllowHost writes the env change through the normal app update.
func (rt *Router) handleApplyAllowHost(w http.ResponseWriter, r *http.Request) {
	out, env, ok := rt.allowHostPlan(w, r)
	if !ok {
		return
	}
	if out.Action != allowHostEnv {
		writeError(w, http.StatusConflict, "there is no environment variable change to apply")
		return
	}
	next := make(map[string]string, len(env))
	for k, v := range env {
		next[k] = v
	}
	next[out.Variable] = out.Value
	path := "/api/v1/apps/" + url.PathEscape(r.PathValue("name"))
	if err := rt.iacDoer(r).Do(r.Context(), http.MethodPut, path, map[string]any{"env": next}, nil); err != nil {
		var se *iac.StatusError
		if errors.As(err, &se) {
			writeError(w, se.Status, se.Message)
			return
		}
		rt.internalError(w, "api: allow host: apply", err)
		return
	}
	out.Applied = true
	writeJSON(w, http.StatusOK, out)
}
