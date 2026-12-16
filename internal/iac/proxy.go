package iac

import (
	"context"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
)

// proxyDocName is the only name of a ProxyIntegration document: the managed
// proxy is one setting per control plane.
const proxyDocName = "default"

const (
	proxyModeOff     = "off"
	proxyModeTraefik = "traefik_file"
	proxyModeNginx   = "nginx_file"
)

// proxyProviderModes maps a declared provider to the saved integration mode.
// Caddy and HAProxy only get a snippet, so they map to the off mode.
var proxyProviderModes = map[string]string{
	"off": proxyModeOff, "traefik": proxyModeTraefik, "nginx": proxyModeNginx,
	"caddy": proxyModeOff, "haproxy": proxyModeOff,
}

// proxyFieldKeys are the settings a document may pin; the rest keep live values.
var proxyFieldKeys = []string{"dynamic_dir", "entrypoint_http", "entrypoint_https", "cert_resolver", "upstream_host", "container", "cert_dir", "webroot"}

// liveProxy is the part of GET /api/v1/system/proxy-integration the plan reads.
type liveProxy struct {
	Settings map[string]string `json:"settings"`
	Domains  []struct {
		File  string `json:"file"`
		State string `json:"state"`
	} `json:"domains"`
}

// driftFiles names the managed files whose content differs from what the
// provider would write now. Names only, never content.
func (lp *liveProxy) driftFiles() []string {
	// ref: 20fd654493f2
	if lp.Settings["integration"] == proxyModeOff || lp.Settings["integration"] == "" {
		return nil
	}
	var out []string
	for _, d := range lp.Domains {
		if d.State == "stale" || d.State == "missing" {
			out = append(out, d.File)
		}
	}
	sort.Strings(out)
	return out
}

func buildProxyIntegration(d *Document, s *issueSink) map[string]any {
	var sp struct {
		Provider        string `yaml:"provider"`
		DynamicDir      string `yaml:"dynamic_dir"`
		EntrypointHTTP  string `yaml:"entrypoint_http"`
		EntrypointHTTPS string `yaml:"entrypoint_https"`
		CertResolver    string `yaml:"cert_resolver"`
		UpstreamHost    string `yaml:"upstream_host"`
		Container       string `yaml:"container"`
		CertDir         string `yaml:"cert_dir"`
		Webroot         string `yaml:"webroot"`
	}
	decodeSpec(d, &sp, s)
	if d.Name != proxyDocName {
		s.at("metadata.name", "a ProxyIntegration is named %q: there is one managed proxy per control plane", proxyDocName)
	}
	mode, ok := proxyProviderModes[sp.Provider]
	if !ok {
		s.at("spec.provider", "provider must be one of off, traefik, nginx, caddy or haproxy")
	}
	if sp.DynamicDir != "" && !filepath.IsAbs(sp.DynamicDir) {
		s.at("spec.dynamic_dir", "dynamic_dir must be an absolute path")
	}
	f := map[string]any{"provider": sp.Provider, "integration": mode}
	for k, v := range map[string]string{
		"dynamic_dir": sp.DynamicDir, "entrypoint_http": sp.EntrypointHTTP, "entrypoint_https": sp.EntrypointHTTPS,
		"cert_resolver": sp.CertResolver, "upstream_host": sp.UpstreamHost, "container": sp.Container,
		"cert_dir": sp.CertDir, "webroot": sp.Webroot,
	} {
		putIf(f, k, v)
	}
	return f
}

func (l loader) proxyIntegration(ctx context.Context, res []*Resource) error {
	for _, r := range res {
		if r.Kind != KindProxyIntegration || l.st.proxy != nil {
			continue
		}
		var lp liveProxy
		if err := l.fetch(ctx, r.Key(), "read proxy integration", "/api/v1/system/proxy-integration", &lp); err != nil {
			return err
		}
		if _, denied := l.st.denied[r.Key()]; !denied {
			l.st.proxy = &lp
		}
	}
	return nil
}

// planProxyIntegration saves the declared settings through the same PUT the
// dashboard uses, which validates, writes, reloads and reverts on a refusal.
// With settings equal it rewrites drifted files through the apply endpoint.
func (p *planner) planProxyIntegration(r *Resource) {
	if p.deniedItem(r, r.Key()) {
		return
	}
	lp := p.st.proxy
	if lp == nil {
		p.fail(r, "proxy integration cannot be read on this control plane")
		return
	}
	provider, _ := r.Fields["provider"].(string)
	if provider == "caddy" || provider == "haproxy" {
		r.Warnings = append(r.Warnings, provider+" only gets a configuration snippet to apply by hand, so the managed integration stays off")
	}
	want := map[string]any{"integration": r.Fields["integration"]}
	body := map[string]string{}
	for k, v := range lp.Settings {
		body[k] = v
	}
	body["integration"] = r.Fields["integration"].(string)
	for _, k := range proxyFieldKeys {
		if v, ok := r.Fields[k].(string); ok {
			want[k] = v
			body[k] = v
		}
	}
	live := map[string]any{}
	for k := range want {
		live[k] = lp.Settings[k]
	}
	changes, _ := diffFields(want, live, nil, false)
	drift := lp.driftFiles()
	switch {
	case len(changes) > 0:
		it := p.add(r, ActionUpdate, changes, nil, func(ctx context.Context, x *executor) error {
			return x.do(ctx, http.MethodPut, "/api/v1/settings/proxy-integration", body, nil)
		})
		if len(drift) > 0 {
			it.Reason = "also rewrites drifted files: " + strings.Join(drift, ", ")
		}
	case len(drift) > 0:
		p.add(r, ActionUpdate, []FieldChange{{Path: "files", Op: OpChange, Old: "drifted: " + strings.Join(drift, ", "), New: "in sync"}}, nil, func(ctx context.Context, x *executor) error {
			return x.do(ctx, http.MethodPost, "/api/v1/system/proxy-integration/apply", nil, nil)
		})
	default:
		p.add(r, ActionNoop, nil, nil, nil)
	}
}

// proxyExportDoc renders live settings as one ProxyIntegration document.
func proxyExportDoc(settings map[string]string) outDoc {
	provider := "off"
	switch settings["integration"] {
	case proxyModeTraefik:
		provider = "traefik"
	case proxyModeNginx:
		provider = "nginx"
	}
	spec := map[string]any{"provider": provider}
	for _, k := range proxyFieldKeys {
		if v := settings[k]; v != "" {
			spec[k] = v
		}
	}
	return outDoc{Version: SchemaVersion, Kind: KindProxyIntegration, Metadata: outMeta{Name: proxyDocName}, Spec: spec}
}

func (e *exporter) proxy(ctx context.Context, l loader) error {
	var lp liveProxy
	if err := l.fetch(ctx, "proxy", "read proxy integration", "/api/v1/system/proxy-integration", &lp); err != nil {
		return err
	}
	e.docs = append(e.docs, proxyExportDoc(lp.Settings))
	return nil
}

// RenderProxyDocument renders a ProxyIntegration document from settings read
// elsewhere (the CLI proxy export and the nginx import share it).
func RenderProxyDocument(settings map[string]string) (string, error) {
	e := &exporter{docs: []outDoc{proxyExportDoc(settings)}}
	res, err := e.render()
	if err != nil || len(res.Files) == 0 {
		return "", err
	}
	return res.Files[0].Content, nil
}
