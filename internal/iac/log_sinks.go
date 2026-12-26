package iac

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

const (
	exportDestinationsPath = "/api/v1/export/destinations"
	drainDeniedKey         = "log drains"
	sinkDeniedKey          = "export destinations"
)

// exportOptionKeys pairs the file spelling of a destination option with its API field.
var exportOptionKeys = map[string]string{
	"prefix": "prefix", "labels": "labels", "intervalSeconds": "interval_seconds", "backfill": "backfill",
	"region": "region", "site": "site", "dataset": "dataset", "username": "username", "auth": "auth",
	"index": "index", "source": "source", "sourceType": "source_type", "gzip": "gzip",
	"insecureSkipVerify": "insecure_skip_verify", "facility": "facility", "appName": "app_name",
}

const (
	storageTargetField = "storageTarget"
	storageTargetWire  = "storage_target_id"
)

var drainTypes = map[string]bool{"http": true, "syslog": true, "splunk": true, "elasticsearch": true}

type logDrainSpec struct {
	Type       string            `yaml:"type"`
	Target     string            `yaml:"target"`
	Enabled    *bool             `yaml:"enabled"`
	Index      string            `yaml:"index"`
	Username   string            `yaml:"username"`
	HeaderName string            `yaml:"headerName"`
	Header     *channelSecretRef `yaml:"header"`
	Token      *channelSecretRef `yaml:"token"`
}

type exportDestinationSpec struct {
	Type     string                      `yaml:"type"`
	Endpoint string                      `yaml:"endpoint"`
	Enabled  *bool                       `yaml:"enabled"`
	Apps     []string                    `yaml:"apps"`
	MinLevel string                      `yaml:"minLevel"`
	Options  map[string]any              `yaml:"options"`
	Headers  map[string]channelSecretRef `yaml:"headers"`
	HMACKey  *channelSecretRef           `yaml:"hmacKey"`
	APIKey   *channelSecretRef           `yaml:"apiKey"`
}

type wireDrain struct {
	Type       string `json:"type"`
	Target     string `json:"target"`
	Enabled    bool   `json:"enabled"`
	HeaderName string `json:"header_name"`
	Index      string `json:"index"`
	Username   string `json:"username"`
}

type wireExportDestination struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Kind        string         `json:"kind"`
	Endpoint    string         `json:"endpoint"`
	Enabled     bool           `json:"enabled"`
	Apps        []string       `json:"apps"`
	MinLevel    string         `json:"min_level"`
	Options     map[string]any `json:"options"`
	HeaderNames []string       `json:"header_names"`
	HasHMACKey  bool           `json:"has_hmac_key"`
	HasAPIKey   bool           `json:"has_api_key"`
}

// carriesCredential reports a URL that must not be written to a file.
func carriesCredential(target string) bool {
	// ref: 86b4c64f0349
	// The masked form is matched here: importing alerting would make an import cycle.
	if target == hiddenValue || strings.HasSuffix(target, "/"+hiddenValue) {
		return true
	}
	if target == "" || target == localSyslogTarget {
		return false
	}
	u, err := parseSinkURL(target)
	return err != nil || u.Opaque != "" || u.User != nil || u.RawQuery != "" || u.Fragment != ""
}

// localSyslogTarget is the drain target for the server's own syslog daemon.
const localSyslogTarget = "local"

// parseSinkURL also takes a bare host:port, which url.Parse alone refuses.
func parseSinkURL(target string) (*url.URL, error) {
	if !strings.Contains(target, "://") {
		target = "//" + target
	}
	return url.Parse(target)
}

// carriesPath reports a drain target with a path, where webhook style services put their token.
func carriesPath(target string) bool {
	if target == localSyslogTarget {
		return false
	}
	u, err := parseSinkURL(target)
	return err != nil || strings.Trim(u.Path, "/") != ""
}

// knownSinkPaths are the public ingest paths a destination endpoint may keep in a file; anything else
// can be a token.
var knownSinkPaths = map[string]bool{
	"": true, "/v1/logs": true, "/v1/traces": true, "/v1/metrics": true,
	"/otlp": true, "/otlp/v1/logs": true, "/otlp/v1/traces": true, "/otlp/v1/metrics": true,
	"/loki/api/v1/push": true, "/api/v1/push": true, "/api/v1/write": true, "/api/prom/push": true,
	"/_bulk": true, "/services/collector": true, "/services/collector/event": true,
	"/log/v1": true, "/api/v2/logs": true,
}

// hasKnownSinkPath reports whether d's endpoint path is public, so it can be written to a file.
func hasKnownSinkPath(d wireExportDestination) bool {
	u, err := parseSinkURL(d.Endpoint)
	if err != nil {
		return false
	}
	path := strings.TrimRight(u.EscapedPath(), "/")
	if dataset, ok := d.Options["dataset"].(string); ok && dataset != "" && path == "/v1/ingest/"+url.PathEscape(dataset) {
		return true
	}
	return knownSinkPaths[path]
}

func addSecretRef(r *Resource, s *issueSink, field string, ref *channelSecretRef) {
	if ref == nil {
		return
	}
	if ref.SecretRef == "" {
		s.at("spec."+field, "secretRef is required: documents never hold the value itself")
		return
	}
	r.Fields[field] = map[string]any{secretRefKey: ref.SecretRef}
	r.SecretRefs = append(r.SecretRefs, ref.SecretRef)
}

func checkSinkURL(s *issueSink, field, target string) {
	u, err := parseSinkURL(target)
	switch {
	case err != nil:
		// The parse error quotes the target, which can hold a credential.
		s.at("spec."+field, "must be a valid URL")
	case u.User != nil:
		s.at("spec."+field, "do not put a password in the URL; use a secretRef")
	case u.RawQuery != "" || u.ForceQuery:
		s.at("spec."+field, "do not put a query string in the URL; use a secretRef for a token")
	}
}

func buildLogDrain(d *Document, r *Resource, s *issueSink) {
	var sp logDrainSpec
	decodeSpec(d, &sp, s)
	if !drainTypes[sp.Type] {
		s.at("spec.type", "type must be http, syslog, splunk or elasticsearch")
	}
	if strings.TrimSpace(sp.Target) == "" {
		s.at("spec.target", "target is required")
	}
	checkSinkURL(s, "target", sp.Target)
	if sp.HeaderName != "" && sp.Type != "http" {
		s.at("spec.headerName", "headerName is only used by an http drain")
	}
	if (sp.Header != nil) != (sp.HeaderName != "") {
		s.at("spec.header", "headerName and header go together")
	}
	r.Fields = map[string]any{"type": sp.Type, "target": sp.Target, "enabled": sp.Enabled == nil || *sp.Enabled}
	putIf(r.Fields, "index", sp.Index)
	putIf(r.Fields, "username", sp.Username)
	putIf(r.Fields, "headerName", sp.HeaderName)
	addSecretRef(r, s, "header", sp.Header)
	addSecretRef(r, s, "token", sp.Token)
	r.SecretRefs = sortedUnique(r.SecretRefs)
}

func buildExportDestination(d *Document, r *Resource, s *issueSink) {
	var sp exportDestinationSpec
	decodeSpec(d, &sp, s)
	if strings.TrimSpace(sp.Type) == "" {
		s.at("spec.type", "type is required, such as logs_loki or audit_s3")
	}
	checkSinkURL(s, "endpoint", sp.Endpoint)
	r.Fields = map[string]any{"type": sp.Type, "enabled": sp.Enabled == nil || *sp.Enabled}
	putIf(r.Fields, "endpoint", sp.Endpoint)
	putIf(r.Fields, "minLevel", sp.MinLevel)
	if len(sp.Apps) > 0 {
		r.Fields["apps"] = anyList(sortedUnique(sp.Apps))
	}
	for k := range sp.Options {
		if _, ok := exportOptionKeys[k]; !ok && k != storageTargetField {
			s.at("spec.options."+k, "unknown option")
		}
	}
	if len(sp.Options) > 0 {
		r.Fields["options"] = sp.Options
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
		r.Fields["headers"] = h
	}
	addSecretRef(r, s, "hmacKey", sp.HMACKey)
	addSecretRef(r, s, "apiKey", sp.APIKey)
	r.SecretRefs = sortedUnique(r.SecretRefs)
}

// drain reads one app's drain; a missing drain (404) is not an error.
func (l loader) drain(ctx context.Context, app string) (*wireDrain, error) {
	var d wireDrain
	err := l.get(ctx, "/api/v1/apps/"+esc(app)+"/log-drain", &d)
	switch {
	case IsNotFound(err) || (err == nil && d.Type == ""):
		return nil, nil
	case err != nil:
		return nil, err
	}
	return &d, nil
}

// logSinks reads live state for the declared LogDrain and ExportDestination documents.
func (l loader) logSinks(ctx context.Context, res []*Resource) error {
	wantSinks := false
	for _, r := range res {
		switch r.Kind {
		case KindLogDrain:
			d, err := l.drain(ctx, r.Name)
			if err != nil {
				if err := l.st.note(drainDeniedKey, fmt.Errorf("get log drain: %w", err)); err != nil {
					return err
				}
				continue
			}
			if d != nil {
				if l.st.drains == nil {
					l.st.drains = map[string]wireDrain{}
				}
				l.st.drains[r.Name] = *d
			}
		case KindExportDestination:
			wantSinks = true
		}
	}
	if !wantSinks {
		return nil
	}
	return l.exportDestinations(ctx)
}

func (l loader) exportDestinations(ctx context.Context) error {
	var list []wireExportDestination
	if err := l.fetch(ctx, sinkDeniedKey, "list export destinations", exportDestinationsPath, &list); err != nil {
		return err
	}
	l.st.sinks = map[string]wireExportDestination{}
	for _, d := range list {
		l.st.sinks[d.Name] = d
	}
	var targets []wireBackupTarget
	err := l.get(ctx, "/api/v1/backup-targets", &targets)
	if err != nil && !IsNotFound(err) && !IsUnavailable(err) && !IsDenied(err) {
		return fmt.Errorf("list backup targets: %w", err)
	}
	l.st.sinkTargets = map[string]string{}
	for _, t := range targets {
		l.st.sinkTargets[t.ID] = t.Name
	}
	return nil
}

func liveDrainFields(d wireDrain) map[string]any {
	f := map[string]any{"type": d.Type, "target": d.Target, "enabled": d.Enabled}
	putIf(f, "index", d.Index)
	putIf(f, "username", d.Username)
	putIf(f, "headerName", d.HeaderName)
	return f
}

func liveSinkFields(st *State, d wireExportDestination) map[string]any {
	f := map[string]any{"type": d.Kind, "enabled": d.Enabled}
	putIf(f, "endpoint", d.Endpoint)
	putIf(f, "minLevel", d.MinLevel)
	if len(d.Apps) > 0 {
		f["apps"] = anyList(sortedUnique(d.Apps))
	}
	opts := map[string]any{}
	for file, wire := range exportOptionKeys {
		if v, ok := d.Options[wire]; ok {
			opts[file] = v
		}
	}
	if id, _ := d.Options[storageTargetWire].(string); id != "" {
		if name := st.sinkTargets[id]; name != "" {
			opts[storageTargetField] = name
		}
	}
	if len(opts) > 0 {
		f["options"] = opts
	}
	return f
}

// onlyDeclared drops live fields the file leaves out: they keep their stored value.
func onlyDeclared(want, live map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range live {
		if _, ok := want[k]; ok {
			out[k] = v
		}
	}
	return out
}

func (p *planner) refSupplied(r *Resource, field string) (name string, ok bool) {
	ref, _ := r.Fields[field].(map[string]any)
	if name = textOf(ref, secretRefKey); name == "" {
		return "", false
	}
	_, ok = p.secretValue(r.Name, name)
	return name, ok
}

func refValue(x *executor, r *Resource, ref any) (string, bool) {
	m, _ := ref.(map[string]any)
	name := textOf(m, secretRefKey)
	if name == "" {
		return "", false
	}
	return lookupSecret(x.opts.Secrets, r.Name, name)
}

func drainBody(x *executor, r *Resource) map[string]any {
	f := r.Fields
	body := map[string]any{"type": f["type"], "target": f["target"], "enabled": f["enabled"]}
	for file, wire := range map[string]string{"index": "index", "username": "username", "headerName": "header_name"} {
		if v, ok := f[file]; ok {
			body[wire] = v
		}
	}
	for file, wire := range map[string]string{"header": "header_value", "token": "token"} {
		if v, ok := refValue(x, r, f[file]); ok {
			body[wire] = v
		}
	}
	return body
}

// planLogDrain sets the drain of the app named by the document; it never removes one.
func (p *planner) planLogDrain(r *Resource) {
	if p.ledgerGate(r) {
		return
	}
	defer p.ledgerNote(r)
	if p.deniedItem(r, drainDeniedKey) {
		return
	}
	if !p.appKnown(r.Name) {
		p.fail(r, "app %q does not exist and is not declared in the files", r.Name)
		return
	}
	live, ok := p.st.drains[r.Name]
	moved := !ok || live.Type != stringField(r.Fields, "type") || live.Target != stringField(r.Fields, "target")
	_, tokenGiven := p.refSupplied(r, "token")
	_, headerGiven := p.refSupplied(r, "header")
	kind := stringField(r.Fields, "type")
	if moved && (kind == "splunk" || kind == "elasticsearch") && !tokenGiven {
		p.failCode(r, CodeRefSecretMissing, "spec.token needs a secretRef with a value (secret flag) for a new or moved %s drain", kind)
		return
	}
	if moved && stringField(r.Fields, "headerName") != "" && !headerGiven {
		p.failCode(r, CodeRefSecretMissing, "spec.header needs a secretRef with a value (secret flag) for a new or moved drain")
		return
	}
	want := map[string]any{}
	for k, v := range r.Fields {
		if k != "header" && k != "token" {
			want[k] = v
		}
	}
	var changes []FieldChange
	if ok {
		changes, _ = diffFields(want, onlyDeclared(want, liveDrainFields(live)), nil, false)
	} else {
		changes = addAll(want, nil)
	}
	for field, given := range map[string]bool{"header": headerGiven, "token": tokenGiven} {
		if given {
			changes = append(changes, FieldChange{Path: field, Op: OpChange, New: hiddenValue})
		}
	}
	if ok && len(changes) == 0 {
		p.add(r, ActionNoop, nil, nil, nil)
		return
	}
	action := ActionUpdate
	if !ok {
		action = ActionCreate
	}
	p.add(r, action, changes, nil, func(ctx context.Context, x *executor) error {
		return x.do(ctx, http.MethodPut, "/api/v1/apps/"+esc(r.Name)+"/log-drain?keep_unset=true", drainBody(x, r), nil)
	})
}

// sinkBody builds a create or partial update; options replace as a whole, so live ones are kept.
func sinkBody(ctx context.Context, x *executor, r *Resource, live *wireExportDestination) (map[string]any, error) {
	f := r.Fields
	body := map[string]any{"name": r.Name, "enabled": f["enabled"]}
	if live == nil {
		body["kind"] = f["type"]
	}
	for file, wire := range map[string]string{"endpoint": "endpoint", "minLevel": "min_level", "apps": "apps"} {
		if v, ok := f[file]; ok {
			body[wire] = v
		}
	}
	if declared, ok := f["options"].(map[string]any); ok {
		opts := map[string]any{}
		if live != nil {
			for k, v := range live.Options {
				opts[k] = v
			}
			delete(opts, "header_names")
			delete(opts, "has_hmac_key")
		}
		for k, v := range declared {
			if k != storageTargetField {
				opts[exportOptionKeys[k]] = v
				continue
			}
			var targets []wireBackupTarget
			if err := x.d.Do(ctx, http.MethodGet, "/api/v1/backup-targets", nil, &targets); err != nil {
				return nil, fmt.Errorf("list backup targets: %w", err)
			}
			id := ""
			for _, t := range targets {
				if t.Name == fmt.Sprint(v) {
					id = t.ID
				}
			}
			if id == "" {
				return nil, fmt.Errorf("storage target %q does not exist", v)
			}
			opts[storageTargetWire] = id
		}
		body["options"] = opts
	}
	if refs, ok := f["headers"].(map[string]any); ok {
		values := map[string]string{}
		for name, ref := range refs {
			if v, given := refValue(x, r, ref); given {
				values[name] = v
			}
		}
		// The API replaces every header at once, so a partial set would drop the rest.
		if len(values) == len(refs) && len(values) > 0 {
			body["headers"] = values
		}
	}
	for file, wire := range map[string]string{"hmacKey": "hmac_key", "apiKey": "api_key"} {
		if v, ok := refValue(x, r, f[file]); ok {
			body[wire] = v
		}
	}
	return body, nil
}

// planExportDestination creates or updates only; a destination is never deleted from files.
func (p *planner) planExportDestination(r *Resource) {
	if p.ledgerGate(r) {
		return
	}
	defer p.ledgerNote(r)
	if p.deniedItem(r, sinkDeniedKey) {
		return
	}
	live, ok := p.st.sinks[r.Name]
	if ok && live.Kind != stringField(r.Fields, "type") {
		p.fail(r, "export destination %q is %s and its type cannot change; delete it first", r.Name, live.Kind)
		return
	}
	refs, _ := r.Fields["headers"].(map[string]any)
	given, missing := []string{}, []string{}
	for _, header := range sortedKeys(refs) {
		ref, _ := refs[header].(map[string]any)
		name := textOf(ref, secretRefKey)
		if _, found := p.secretValue(r.Name, name); found {
			given = append(given, "headers")
		} else {
			missing = append(missing, name)
		}
	}
	for _, field := range []string{"hmacKey", "apiKey"} {
		name, found := p.refSupplied(r, field)
		switch {
		case found:
			given = append(given, field)
		case name != "" && !ok:
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 && (!ok || len(refs) > 0 && len(given) > 0) {
		p.failCode(r, CodeRefSecretMissing, "a value (secret flag) is needed for: %s", strings.Join(missing, ", "))
		return
	}
	want := map[string]any{}
	for k, v := range r.Fields {
		if k != "headers" && k != "hmacKey" && k != "apiKey" {
			want[k] = v
		}
	}
	var changes []FieldChange
	if ok {
		current := onlyDeclared(want, liveSinkFields(p.st, live))
		if wantOpts, has := want["options"].(map[string]any); has {
			liveOpts, _ := current["options"].(map[string]any)
			current["options"] = onlyDeclared(wantOpts, liveOpts)
		}
		changes, _ = diffFields(want, current, nil, false)
	} else {
		changes = addAll(want, nil)
	}
	for _, field := range sortedUnique(given) {
		changes = append(changes, FieldChange{Path: field, Op: OpChange, New: hiddenValue})
	}
	apply := func(method, path string, cur *wireExportDestination) func(context.Context, *executor) error {
		return func(ctx context.Context, x *executor) error {
			body, err := sinkBody(ctx, x, r, cur)
			if err != nil {
				return err
			}
			return x.do(ctx, method, path, body, nil)
		}
	}
	switch {
	case !ok:
		p.add(r, ActionCreate, changes, nil, apply(http.MethodPost, exportDestinationsPath, nil))
	case len(changes) == 0:
		p.add(r, ActionNoop, nil, nil, nil)
	default:
		p.add(r, ActionUpdate, changes, nil, apply(http.MethodPatch, exportDestinationsPath+"/"+esc(live.ID), &live))
	}
}

func sinkSecretName(prefix, name, suffix string) string {
	n := secretNameUnsafe.ReplaceAllString(strings.ToUpper(name), "_")
	return prefix + "_" + strings.Trim(n, "_") + "_" + suffix
}

// drainDocs writes one LogDrain per exported app that has one.
func (e *exporter) drainDocs(ctx context.Context, l loader, apps []wireApp) {
	unknown := false
	for _, a := range apps {
		d, err := l.drain(ctx, a.Name)
		if err != nil {
			unknown = unknown || !IsUnavailable(err)
			continue
		}
		if d == nil {
			continue
		}
		if carriesCredential(d.Target) {
			e.warns = append(e.warns, fmt.Sprintf("log drain of app %q was not exported: its target holds a credential or is masked", a.Name))
			continue
		}
		if carriesPath(d.Target) {
			e.warns = append(e.warns, fmt.Sprintf("log drain of app %q was not exported: its target has a path, which can hold a token", a.Name))
			continue
		}
		spec := liveDrainFields(*d)
		if d.HeaderName != "" {
			spec["header"] = map[string]any{secretRefKey: sinkSecretName("DRAIN", a.Name, "HEADER")}
		}
		if d.Type == "splunk" || d.Type == "elasticsearch" {
			spec["token"] = map[string]any{secretRefKey: sinkSecretName("DRAIN", a.Name, "TOKEN")}
		}
		e.docs = append(e.docs, outDoc{Version: SchemaVersion, Kind: KindLogDrain, Metadata: outMeta{Name: a.Name}, Spec: spec})
	}
	if unknown {
		e.warns = append(e.warns, "some app log drains are not exported; they could not be read")
	}
}

// sinkDocs writes one ExportDestination per destination, with references in place of credentials.
func (e *exporter) sinkDocs(ctx context.Context, l loader) error {
	if err := l.exportDestinations(ctx); err != nil {
		var se *StatusError
		if errors.As(err, &se) && se.Status == http.StatusNotFound {
			return nil
		}
		return err
	}
	if err, denied := e.st.denied[sinkDeniedKey]; denied {
		if !IsUnavailable(err) {
			e.warns = append(e.warns, "export destinations are not exported; how many exist is unknown")
		}
		return nil
	}
	for _, name := range sortedKeys(e.st.sinks) {
		d := e.st.sinks[name]
		if !channelNameRe.MatchString(name) || carriesCredential(d.Endpoint) {
			e.warns = append(e.warns, fmt.Sprintf("export destination %q was not exported: its name is not usable in a file, or its endpoint holds a credential or is masked", name))
			continue
		}
		if !hasKnownSinkPath(d) {
			e.warns = append(e.warns, fmt.Sprintf("export destination %q was not exported: its endpoint has a path that is not a known ingest path and can hold a token", name))
			continue
		}
		spec := liveSinkFields(e.st, d)
		if len(d.HeaderNames) > 0 {
			h := map[string]any{}
			for _, header := range d.HeaderNames {
				h[header] = map[string]any{secretRefKey: sinkSecretName("EXPORT", name, secretNameUnsafe.ReplaceAllString(strings.ToUpper(header), "_"))}
			}
			// A vendor key shows up as headers too; only one of the two is written.
			if !d.HasAPIKey {
				spec["headers"] = h
			}
		}
		if d.HasAPIKey {
			spec["apiKey"] = map[string]any{secretRefKey: sinkSecretName("EXPORT", name, "API_KEY")}
		}
		if d.HasHMACKey {
			spec["hmacKey"] = map[string]any{secretRefKey: sinkSecretName("EXPORT", name, "HMAC_KEY")}
		}
		e.docs = append(e.docs, outDoc{Version: SchemaVersion, Kind: KindExportDestination, Metadata: outMeta{Name: name}, Spec: spec})
	}
	return nil
}
