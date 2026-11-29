package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/glincker/levelrail/internal/addons"
	"github.com/glincker/levelrail/internal/version"
	"github.com/glincker/levelrail/kit/semver"
)

const (
	doctorAddonsIndex     = "addons_index"
	doctorAddonsFresh     = "addons_index_fresh"
	doctorAddonsRoot      = "addons_trust_root"
	doctorAddonsPackHash  = "addons_pack_hash"
	doctorAddonsRevoked   = "addons_revoked"
	doctorAddonsMinServer = "addons_min_version"
)

// doctorCheckAddons reports nothing while add-ons are off, so a default install shows no new rows.
func (rt *Router) doctorCheckAddons(ctx context.Context) []doctorCheckResource {
	cfg := rt.runtimeSettings.ReadAddonsLimits(ctx)
	if !cfg.Enabled {
		return nil
	}
	cli := rt.cliName()
	row := func(code, name, status, msg, fix string) doctorCheckResource {
		return doctorCheckResource{Code: code, Name: name, Status: status, Message: msg, Fix: fix}
	}
	out := []doctorCheckResource{}
	roots := addons.Roots(addons.PinnedRoots(), cfg.TrustedRoots)
	if len(roots) == 0 {
		out = append(out, row(doctorAddonsRoot, "Add-on trust root", doctorStatusWarn,
			"Add-ons are enabled but no signing root is pinned or trusted, so every index is refused", ""))
	} else {
		out = append(out, row(doctorAddonsRoot, "Add-on trust root", doctorStatusOK, fmt.Sprintf("%d signing roots trusted", len(roots)), ""))
	}

	lim := addonLimits(cfg)
	// Age is skipped here so a stale index still reports its signature and revocations.
	sigLim := lim
	sigLim.IndexMaxAge = 0
	idx, err := rt.addonClient().Cached(roots, sigLim)
	switch {
	case errors.Is(err, addons.ErrNoIndex):
		out = append(out, row(doctorAddonsIndex, "Add-on index", doctorStatusWarn,
			"No add-on index has been fetched yet", cli+" addons refresh"))
	case err != nil:
		out = append(out, row(doctorAddonsIndex, "Add-on index", doctorStatusFail,
			"The cached add-on index does not verify: "+err.Error(), cli+" addons refresh"))
	default:
		out = append(out, row(doctorAddonsIndex, "Add-on index", doctorStatusOK,
			fmt.Sprintf("Signed index verified, sequence %d", idx.Sequence), ""))
		if _, err := rt.addonClient().Cached(roots, lim); errors.Is(err, addons.ErrIndexStale) {
			out = append(out, row(doctorAddonsFresh, "Add-on index freshness", doctorStatusWarn,
				"The add-on index is older than the allowed age, so new revocations may be missed", cli+" addons refresh"))
		} else {
			out = append(out, row(doctorAddonsFresh, "Add-on index freshness", doctorStatusOK, "The add-on index is fresh", ""))
		}
	}

	req, rerr := http.NewRequestWithContext(ctx, http.MethodGet, "/", nil)
	if rerr != nil {
		return out
	}
	st, on, err := rt.addonStore(req)
	if !on || err != nil {
		return out
	}
	list, err := st.List()
	if err != nil {
		return out
	}
	var tampered, revoked, tooNew []string
	for _, in := range list {
		m, ierr := st.Inspect(in.Kind, in.ID)
		if ierr != nil {
			tampered = append(tampered, in.ID)
		} else if cmp, ok := semver.Compare(m.MinLevelrail, version.Version); ok && cmp > 0 {
			tooNew = append(tooNew, in.ID)
		}
		if _, r := idx.IsRevoked(in.ID, in.Version, in.ManifestSHA256); r {
			revoked = append(revoked, in.ID)
		}
	}
	out = append(out, addonListRow(doctorAddonsPackHash, "Installed add-on integrity", doctorStatusFail, tampered,
		"Installed pack no longer matches its recorded hash: %v", "All installed add-ons match their recorded hashes", cli+" addons remove <id>"))
	out = append(out, addonListRow(doctorAddonsRevoked, "Revoked add-ons", doctorStatusWarn, revoked,
		"Installed add-ons revoked by the index: %v", "No installed add-on is revoked", cli+" addons refresh"))
	out = append(out, addonListRow(doctorAddonsMinServer, "Add-on version requirement", doctorStatusWarn, tooNew,
		"Installed add-ons need a newer server than this one: %v", "Every installed add-on fits this server version", ""))
	return out
}

func addonListRow(code, name, badStatus string, ids []string, badFmt, okMsg, fix string) doctorCheckResource {
	if len(ids) == 0 {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: okMsg}
	}
	return doctorCheckResource{Code: code, Name: name, Status: badStatus, Message: fmt.Sprintf(badFmt, ids), Fix: fix}
}
