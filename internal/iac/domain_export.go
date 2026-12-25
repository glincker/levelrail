package iac

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

// oneDomain exports the Domain document of a single host.
func (e *exporter) oneDomain(ctx context.Context) (ExportResult, error) {
	// ref: 9cb629abcbce
	apps, err := e.selectApps(ctx)
	if err != nil {
		return ExportResult{}, err
	}
	for _, a := range apps {
		if err := e.domainDocs(ctx, a); err != nil {
			return ExportResult{}, err
		}
	}
	if len(e.docs) == 0 {
		return ExportResult{}, &StatusError{Status: http.StatusNotFound, Message: fmt.Sprintf("domain %q was not found", e.opts.Domain)}
	}
	return e.render()
}

// edgeSpec adds every configured edge section of host to spec.
func (e *exporter) edgeSpec(ctx context.Context, a wireApp, host string, spec map[string]any) error {
	live := &liveDomain{edge: map[string]map[string]any{}}
	for i := range edgeSections {
		sec := &edgeSections[i]
		err := readEdge(ctx, e.d, a.Name, host, sec, live)
		switch {
		case IsNotFound(err) || IsUnavailable(err):
			continue
		case IsDenied(err):
			e.warnDomain(host, sec.name+" is not readable with this token and was not exported")
			continue
		case err != nil:
			return fmt.Errorf("read %s of domain %s: %w", sec.name, host, err)
		}
		have := live.edge[sec.name]
		if have != nil && sec.align != nil {
			have = sec.align(have, nil)
		}
		if err := e.edgeValue(ctx, a, host, sec, have, spec); err != nil {
			return err
		}
	}
	return nil
}

func (e *exporter) warnDomain(host, what string) {
	e.warns = append(e.warns, "domain "+host+": "+what)
}

func (e *exporter) edgeValue(ctx context.Context, a wireApp, host string, sec *edgeSection, have map[string]any, spec map[string]any) error {
	switch {
	case have == nil, sec.name == sectionTLS && have["mode"] != tlsCustom:
		return nil
	case sec.name == sectionNoindex:
		if have["hidden"] == true {
			spec[sec.name] = true
		}
		return nil
	case e.opts.Portable && sec.needsRoot:
		e.warnDomain(host, sec.name+" was left out of the archive; set it again before sending traffic to the copy")
		return nil
	case holdsCredential(have, ""):
		e.warnDomain(host, sec.name+" may hold a credential and was not exported")
		return nil
	}
	if e.opts.Portable && sec.name == sectionRoutes {
		inside, err := e.routesInside(ctx, a, have)
		if err != nil {
			return err
		}
		if !inside {
			e.warnDomain(host, "routes send traffic to an app outside the project and were left out of the archive")
			return nil
		}
	}
	have = copyFields(have)
	for field := range sec.secrets {
		have[field] = map[string]any{secretRefKey: exportSecretName(sec.name, field, host)}
	}
	if len(sec.secrets) > 0 {
		e.warnDomain(host, sec.name+" values are not exported; the named secrets keep the stored value until you supply a new one")
	}
	spec[sec.name] = plainNumbers(have)
	return nil
}

func (e *exporter) routesInside(ctx context.Context, a wireApp, section map[string]any) (bool, error) {
	for _, target := range routeApps(map[string]any{sectionRoutes: section}) {
		var w wireApp
		err := e.d.Do(ctx, http.MethodGet, "/api/v1/apps/"+esc(target), nil, &w)
		if IsNotFound(err) || IsDenied(err) {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("read app %s: %w", target, err)
		}
		if w.ProjectID != a.ProjectID {
			return false, nil
		}
	}
	return true, nil
}

// exportSecretName gives each host its own secret name, stable between exports.
func exportSecretName(section, field, host string) string {
	raw := strings.ToUpper(snakeName(section)) + "_" + strings.ToUpper(field) + "_" + host
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' {
			return r - 'a' + 'A'
		}
		if r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '_'
	}, raw)
}

// plainNumbers turns whole float64 values back into integers, so large sizes never print as exponents.
func plainNumbers(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, child := range t {
			out[k] = plainNumbers(child)
		}
		return out
	case []any:
		out := slices.Clone(t)
		for i := range out {
			out[i] = plainNumbers(out[i])
		}
		return out
	case float64:
		if t == float64(int64(t)) {
			return int64(t)
		}
	}
	return v
}
