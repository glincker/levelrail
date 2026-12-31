package iac

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/monitor"
)

const monitorsPath = "/api/v1/monitors"

// monitorDeniedKey marks an install whose monitor feature is off or unreadable.
const monitorDeniedKey = "monitors"

type monitorSpec struct {
	Type            string                      `yaml:"type"`
	Enabled         *bool                       `yaml:"enabled"`
	Interval        string                      `yaml:"interval"`
	Timeout         string                      `yaml:"timeout"`
	URL             string                      `yaml:"url"`
	Method          string                      `yaml:"method"`
	Headers         map[string]channelSecretRef `yaml:"headers"`
	Expect          []string                    `yaml:"expect"`
	Contains        string                      `yaml:"contains"`
	FollowRedirects bool                        `yaml:"followRedirects"`
	Host            string                      `yaml:"host"`
	Port            int                         `yaml:"port"`
	Grace           string                      `yaml:"grace"`
	WarnDays        int                         `yaml:"warnDays"`
	CritDays        int                         `yaml:"critDays"`
}

var monitorKinds = map[string]bool{
	monitor.KindHTTP: true, monitor.KindTCP: true, monitor.KindHeartbeat: true,
	monitor.KindTLS: true, monitor.KindDNS: true, monitor.KindPing: true, monitor.KindWebSocket: true,
}

var monitorHeaderRe = lazyre.New(`^[A-Za-z0-9-]{1,64}$`)

func buildMonitor(d *Document, r *Resource, s *issueSink) {
	// ref: 1413c9e87a42
	var sp monitorSpec
	decodeSpec(d, &sp, s)
	if !monitorKinds[sp.Type] {
		s.at("spec.type", "type must be http, tcp, heartbeat, tls, dns, ping or websocket")
	}
	switch sp.Type {
	case monitor.KindHTTP:
		if !strings.HasPrefix(sp.URL, "http://") && !strings.HasPrefix(sp.URL, "https://") {
			s.at("spec.url", "an http monitor needs a url starting with http:// or https://")
		}
	case monitor.KindWebSocket:
		if !strings.HasPrefix(sp.URL, "ws://") && !strings.HasPrefix(sp.URL, "wss://") {
			s.at("spec.url", "a websocket monitor needs a url starting with ws:// or wss://")
		}
	case monitor.KindTCP:
		if sp.Host == "" || sp.Port < 1 || sp.Port > 65535 {
			s.at("spec.host", "a tcp monitor needs a host and a port from 1 to 65535")
		}
	case monitor.KindTLS, monitor.KindDNS, monitor.KindPing:
		if sp.Host == "" {
			s.at("spec.host", "a %s monitor needs a host", sp.Type)
		}
	}
	f := map[string]any{"type": sp.Type, "enabled": sp.Enabled == nil || *sp.Enabled}
	for _, k := range []struct{ name, value string }{{"interval", sp.Interval}, {"timeout", sp.Timeout}, {"grace", sp.Grace}} {
		n, err := normDuration(k.value)
		if err != nil {
			s.at("spec."+k.name, "%v", err)
		}
		putIf(f, k.name, n)
	}
	if sp.Interval == "" {
		s.at("spec.interval", "interval is required, such as 60s")
	}
	putIf(f, "url", sp.URL)
	putIf(f, "method", strings.ToUpper(sp.Method))
	putIf(f, "contains", sp.Contains)
	putIf(f, "host", sp.Host)
	if len(sp.Expect) > 0 {
		list := make([]any, 0, len(sp.Expect))
		for _, e := range sp.Expect {
			if _, err := parseStatusRange(e); err != nil {
				s.at("spec.expect", "%v", err)
			}
			list = append(list, e)
		}
		f["expect"] = list
	}
	if sp.FollowRedirects {
		f["followRedirects"] = true
	}
	for k, v := range map[string]int{"port": sp.Port, "warnDays": sp.WarnDays, "critDays": sp.CritDays} {
		if v != 0 {
			f[k] = v
		}
	}
	if len(sp.Headers) > 0 {
		h := map[string]any{}
		for name, ref := range sp.Headers {
			if !monitorHeaderRe.MatchString(name) {
				s.at("spec.headers", "header name %q must be letters, digits and dashes", name)
			}
			if ref.SecretRef == "" {
				s.at("spec.headers."+name, "secretRef is required: documents never hold a header value")
				continue
			}
			h[name] = map[string]any{secretRefKey: ref.SecretRef}
			r.SecretRefs = append(r.SecretRefs, ref.SecretRef)
		}
		f["headers"] = h
	}
	r.Fields = f
	r.SecretRefs = sortedUnique(r.SecretRefs)
}

// parseStatusRange reads "200" or "200-399".
func parseStatusRange(s string) (monitor.StatusRange, error) {
	lo, hi, ranged := strings.Cut(strings.TrimSpace(s), "-")
	if !ranged {
		hi = lo
	}
	a, errA := strconv.Atoi(strings.TrimSpace(lo))
	b, errB := strconv.Atoi(strings.TrimSpace(hi))
	if errA != nil || errB != nil || a < 100 || b > 599 || a > b {
		return monitor.StatusRange{}, fmt.Errorf("expect %q must be a status or a range such as 200-399", s)
	}
	return monitor.StatusRange{Min: a, Max: b}, nil
}

func formatStatusRanges(in []monitor.StatusRange) []any {
	out := make([]any, 0, len(in))
	for _, r := range in {
		if r.Min == r.Max {
			out = append(out, strconv.Itoa(r.Min))
		} else {
			out = append(out, fmt.Sprintf("%d-%d", r.Min, r.Max))
		}
	}
	return out
}

func (l loader) monitors(ctx context.Context) error {
	var list []wireMonitor
	err := l.get(ctx, monitorsPath, &list)
	// The routes answer 404 while monitoring is off.
	if IsNotFound(err) {
		l.st.denied[monitorDeniedKey] = err
		return nil
	}
	if err != nil {
		return l.st.note(monitorDeniedKey, fmt.Errorf("list monitors: %w", err))
	}
	l.st.monitors, l.st.monitorDupes = map[string]wireMonitor{}, map[string]bool{}
	for _, m := range list {
		if _, seen := l.st.monitors[m.Name]; seen {
			l.st.monitorDupes[m.Name] = true
		}
		l.st.monitors[m.Name] = m
	}
	return nil
}

// liveMonitorFields renders a listed monitor in file spelling. Header values are never read back.
func liveMonitorFields(m wireMonitor) map[string]any {
	f := map[string]any{"type": m.Kind, "enabled": m.Enabled}
	putIf(f, "interval", fmtDuration(time.Duration(m.IntervalSeconds)*time.Second))
	putIf(f, "timeout", fmtDuration(time.Duration(m.TimeoutMS)*time.Millisecond))
	putIf(f, "grace", fmtDuration(time.Duration(m.GraceSeconds)*time.Second))
	putIf(f, "url", m.URL)
	putIf(f, "method", m.Method)
	putIf(f, "contains", m.Contains)
	putIf(f, "host", m.Host)
	if len(m.Expect) > 0 {
		f["expect"] = formatStatusRanges(m.Expect)
	}
	if m.FollowRedirects {
		f["followRedirects"] = true
	}
	for k, v := range map[string]int{"port": m.Port, "warnDays": m.WarnDays, "critDays": m.CritDays} {
		if v != 0 {
			f[k] = v
		}
	}
	return f
}

// monitorBody maps the declared fields to the API; absent ones keep their stored value on update.
func monitorBody(x *executor, r *Resource) (map[string]any, error) {
	f := r.Fields
	body := map[string]any{"name": r.Name, "kind": f["type"], "enabled": f["enabled"]}
	for field, wire := range map[string]struct {
		key  string
		unit time.Duration
	}{"interval": {"interval_seconds", time.Second}, "timeout": {"timeout_ms", time.Millisecond}, "grace": {"grace_seconds", time.Second}} {
		if v := stringField(f, field); v != "" {
			d, err := time.ParseDuration(v)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", field, err)
			}
			body[wire.key] = int(d / wire.unit)
		}
	}
	for field, wire := range map[string]string{"url": "url", "method": "method", "contains": "contains", "host": "host",
		"port": "port", "followRedirects": "follow_redirects", "warnDays": "warn_days", "critDays": "crit_days"} {
		if v, ok := f[field]; ok {
			body[wire] = v
		}
	}
	if list, ok := f["expect"].([]any); ok {
		ranges := make([]monitor.StatusRange, 0, len(list))
		for _, e := range list {
			sr, err := parseStatusRange(fmt.Sprint(e))
			if err != nil {
				return nil, err
			}
			ranges = append(ranges, sr)
		}
		body["expect"] = ranges
	}
	if refs, ok := f["headers"].(map[string]any); ok {
		values := map[string]string{}
		for name, raw := range refs {
			ref, _ := raw.(map[string]any)
			if v, given := lookupSecret(x.opts.Secrets, r.Name, textOf(ref, secretRefKey)); given {
				values[name] = v
			}
		}
		// The API replaces every header at once, so a partial set would drop the rest.
		if len(values) == len(refs) && len(values) > 0 {
			body["headers"] = values
		}
	}
	return body, nil
}

// planMonitor creates or updates only; a monitor is never deleted from files.
func (p *planner) planMonitor(r *Resource) {
	if p.ledgerGate(r) {
		return
	}
	defer p.ledgerNote(r)
	if err, off := p.st.denied[monitorDeniedKey]; off && IsNotFound(err) {
		p.failCode(r, CodeUnavailable, "uptime monitors are off on this install (set APP_MONITORS_ENABLED)")
		return
	}
	if p.deniedItem(r, monitorDeniedKey) {
		return
	}
	if p.st.monitorDupes[r.Name] {
		p.fail(r, "more than one monitor is named %q; rename them so the file can point at one", r.Name)
		return
	}
	refs, _ := r.Fields["headers"].(map[string]any)
	supplied, missing := 0, []string{}
	for _, name := range sortedKeys(refs) {
		ref, _ := refs[name].(map[string]any)
		secret := textOf(ref, secretRefKey)
		if _, ok := p.secretValue(r.Name, secret); ok {
			supplied++
		} else {
			missing = append(missing, secret)
		}
	}
	live, ok := p.st.monitors[r.Name]
	want := map[string]any{}
	for k, v := range r.Fields {
		if k != "headers" {
			want[k] = v
		}
	}
	if ok && live.Kind != stringField(r.Fields, "type") {
		p.fail(r, "monitor %q is a %s monitor and its type cannot change; delete it first", r.Name, live.Kind)
		return
	}
	if (!ok && len(missing) > 0) || (supplied > 0 && len(missing) > 0) {
		p.failCode(r, CodeRefSecretMissing, "spec.headers needs a value (secret flag) for every header: %s", strings.Join(missing, ", "))
		return
	}
	var changes []FieldChange
	if ok {
		current := liveMonitorFields(live)
		// A field the file leaves out keeps its stored value, so it is not a change.
		for k := range current {
			if _, declared := want[k]; !declared {
				delete(current, k)
			}
		}
		changes, _ = diffFields(want, current, nil, false)
	} else {
		changes = addAll(want, nil)
	}
	if supplied > 0 {
		changes = append(changes, FieldChange{Path: "headers", Op: OpChange, New: hiddenValue})
	}
	apply := func(method, path string) func(context.Context, *executor) error {
		return func(ctx context.Context, x *executor) error {
			body, err := monitorBody(x, r)
			if err != nil {
				return err
			}
			return x.do(ctx, method, path, body, nil)
		}
	}
	switch {
	case !ok:
		p.add(r, ActionCreate, changes, nil, apply(http.MethodPost, monitorsPath))
	case len(changes) == 0:
		p.add(r, ActionNoop, nil, nil, nil)
	default:
		p.add(r, ActionUpdate, changes, nil, apply(http.MethodPatch, monitorsPath+"/"+esc(live.ID)))
	}
}

// monitorDocs writes one document per monitor, with references in place of header values.
func (e *exporter) monitorDocs(ctx context.Context, l loader) error {
	if err := l.monitors(ctx); err != nil {
		return err
	}
	if err, off := e.st.denied[monitorDeniedKey]; off {
		if !IsNotFound(err) && !IsUnavailable(err) {
			e.warns = append(e.warns, "uptime monitors are not exported; how many exist is unknown")
		}
		return nil
	}
	for _, name := range sortedKeys(e.st.monitors) {
		m := e.st.monitors[name]
		if e.st.monitorDupes[name] || !channelNameRe.MatchString(name) {
			e.warns = append(e.warns, fmt.Sprintf("monitor %q was not exported: its name is repeated or not usable in a file", name))
			continue
		}
		if m.Kind == monitor.KindAPI {
			e.warns = append(e.warns, fmt.Sprintf("monitor %q was not exported: api monitors cannot be written to files yet", name))
			continue
		}
		if m.NodeID != "" || len(m.Locations) > 0 {
			e.warns = append(e.warns, fmt.Sprintf("monitor %q: the nodes it runs from are not written to files", name))
		}
		if m.StatusLink {
			e.warns = append(e.warns, fmt.Sprintf("monitor %q: its status page link is not written to files", name))
		}
		if m.Kind == monitor.KindHeartbeat {
			e.warns = append(e.warns, fmt.Sprintf("monitor %q: a new install issues a new ping URL; rotate it to read it and update the job", name))
		}
		spec := liveMonitorFields(m)
		if len(m.HeaderNames) > 0 {
			h := map[string]any{}
			for _, header := range m.HeaderNames {
				n := secretNameUnsafe.ReplaceAllString(strings.ToUpper(name+"_"+header), "_")
				h[header] = map[string]any{secretRefKey: "MONITOR_" + strings.Trim(n, "_")}
			}
			spec["headers"] = h
		}
		e.docs = append(e.docs, outDoc{Version: SchemaVersion, Kind: KindMonitor, Metadata: outMeta{Name: name}, Spec: spec})
	}
	return nil
}
