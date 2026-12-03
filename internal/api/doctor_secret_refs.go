package api

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secretsource"
	"github.com/glincker/levelrail/internal/store"
)

// secretRefChecker is implemented by the connection service; it reports state only.
type secretRefChecker interface {
	CheckRefs(ctx context.Context, refs []secretsource.Ref) []secretsource.RefHealth
}

// collectSecretRefs returns the distinct connection references the apps use, sorted, capped at limit.
func collectSecretRefs(svcs []store.DesiredService, limit int) []secretsource.Ref {
	seen := map[string]secretsource.Ref{}
	for _, s := range svcs {
		for _, v := range s.VaultEnv {
			if v.Conn == "" {
				continue
			}
			ref := secretsource.Ref{Conn: v.Conn, Path: v.Path, Key: v.Key, Version: v.Version}
			seen[ref.String()] = ref
		}
	}
	keys := make([]string, 0, len(seen))
	for k := range seen {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if len(keys) > limit {
		keys = keys[:limit]
	}
	out := make([]secretsource.Ref, 0, len(keys))
	for _, k := range keys {
		out = append(out, seen[k])
	}
	return out
}

// secretRefDoctorResult turns health rows into a doctor row. Messages carry reference names, not values.
func secretRefDoctorResult(rows []secretsource.RefHealth) doctorCheckResource {
	const code, name = "secret_refs", "Secret references"
	var bad []string
	for _, r := range rows {
		if r.Status != secretsource.HealthOK {
			bad = append(bad, fmt.Sprintf("%s is %s", r.Ref, strings.ReplaceAll(r.Status, "_", " ")))
		}
	}
	if len(bad) == 0 {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: fmt.Sprintf("%d secret reference(s) resolve", len(rows))}
	}
	return doctorCheckResource{Code: code, Name: name, Status: doctorStatusWarn, Message: strings.Join(bad, "; "), DocsPath: "/environment-and-secrets"}
}

func (rt *Router) doctorCheckSecretRefs(ctx context.Context) doctorCheckResource {
	const code, name = "secret_refs", "Secret references"
	checker, ok := rt.secretConns.(secretRefChecker)
	if !ok || rt.apps == nil {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusUnknown, Message: "secret connections are not configured"}
	}
	limit := 50
	if rs := rt.RuntimeSettings(); rs != nil {
		limit = rs.Int(ctx, runtimesettings.KeyDoctorSecretRefMax)
	}
	if limit <= 0 {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: "check is turned off (doctor.secret_ref_max_checks is 0)"}
	}
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusUnknown, Message: fmt.Sprintf("could not list apps: %s", err)}
	}
	refs := collectSecretRefs(svcs, limit)
	if len(refs) == 0 {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: "no app uses a secret reference"}
	}
	return secretRefDoctorResult(checker.CheckRefs(ctx, refs))
}
