package iac

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/trafficpolicy"
)

// liveDomain is the live side of a Domain's sections; nil means not configured.
type liveDomain struct {
	redirect  *domainRedirect
	redirects *domainRedirects
	headers   *domainHeaders
}

func domainPath(app, host, section string) string {
	return "/api/v1/apps/" + esc(app) + "/domains/" + esc(host) + "/" + section
}

func readDomainSection(ctx context.Context, d Doer, app, host, section string, out *liveDomain) error {
	var w struct {
		Enabled    bool                    `json:"enabled"`
		TargetURL  string                  `json:"target_url"`
		StatusCode int                     `json:"status_code"`
		Configured bool                    `json:"configured"`
		Settings   trafficpolicy.Redirects `json:"settings"`
		Spec       trafficpolicy.Headers   `json:"spec"`
	}
	if err := d.Do(ctx, http.MethodGet, domainPath(app, host, section), nil, &w); err != nil {
		return err
	}
	switch {
	case section == sectionRedirect && w.Enabled:
		out.redirect = &domainRedirect{To: w.TargetURL, Status: w.StatusCode}
	case section == sectionRedirects && w.Configured:
		v := redirectsFromPolicy(w.Settings)
		out.redirects = &v
	case section == sectionHeaders && w.Configured:
		v := headersFromPolicy(w.Spec)
		out.headers = &v
	}
	return nil
}

func (st *State) hostAttached(app, host string) bool {
	if a, ok := st.apps[app]; ok {
		for _, d := range a.wire.Domains {
			if d == host {
				return true
			}
		}
	}
	return false
}

// domains reads only the sections the files manage, on hosts already attached.
func (l loader) domains(ctx context.Context, res []*Resource) error {
	for _, r := range res {
		if r.Kind != KindDomain {
			continue
		}
		app := stringField(r.Fields, "app")
		if !l.st.hostAttached(app, r.Name) {
			continue
		}
		live := &liveDomain{}
		for _, section := range domainSections {
			if _, managed := r.Fields[section]; !managed {
				continue
			}
			if err := readDomainSection(ctx, l.d, app, r.Name, section, live); err != nil {
				if err := l.st.note(r.Key(), fmt.Errorf("read %s of domain %s: %w", section, r.Name, err)); err != nil {
					return err
				}
			}
		}
		l.st.domains[r.Name] = live
	}
	return nil
}

type domainWrite struct {
	section string
	body    any
}

// domainSectionChanges compares each managed section with live and returns the writes still needed.
func domainSectionChanges(r *Resource, live *liveDomain) ([]FieldChange, []domainWrite, error) {
	if live == nil {
		live = &liveDomain{}
	}
	var changes []FieldChange
	var writes []domainWrite
	for _, section := range domainSections {
		raw, managed := r.Fields[section]
		if !managed {
			continue
		}
		var want, have, body any
		var clearing, configured bool
		switch section {
		case sectionRedirect:
			var v domainRedirect
			if err := remarshal(raw, &v); err != nil {
				return nil, nil, err
			}
			clearing, configured = v.Clear, live.redirect != nil
			want, body = v, map[string]any{"target_url": v.To, "status_code": v.Status}
			if configured {
				have = *live.redirect
			} else {
				have = domainRedirect{}
			}
		case sectionRedirects:
			var v domainRedirects
			if err := remarshal(raw, &v); err != nil {
				return nil, nil, err
			}
			clearing, configured = v.Clear, live.redirects != nil
			want, body = v, v.policy()
			if configured {
				have = *live.redirects
			} else {
				have = domainRedirects{}
			}
		case sectionHeaders:
			var v domainHeaders
			if err := remarshal(raw, &v); err != nil {
				return nil, nil, err
			}
			clearing, configured = v.Clear, live.headers != nil
			want, body = v, v.policy()
			if configured {
				have = *live.headers
			} else {
				have = domainHeaders{}
			}
		}
		if clearing {
			if configured {
				changes = append(changes, flatChanges(section, toMap(have), nil)...)
				writes = append(writes, domainWrite{section: section})
			}
			continue
		}
		if reflect.DeepEqual(toMap(want), toMap(have)) {
			continue
		}
		changes = append(changes, flatChanges(section, toMap(have), toMap(want))...)
		writes = append(writes, domainWrite{section: section, body: body})
	}
	return changes, writes, nil
}

// flatChanges diffs two section maps one key deep.
func flatChanges(section string, have, want map[string]any) []FieldChange {
	keys := map[string]bool{}
	for k := range have {
		keys[k] = true
	}
	for k := range want {
		keys[k] = true
	}
	var out []FieldChange
	for _, k := range sortedKeys(keys) {
		o, inOld := have[k]
		n, inNew := want[k]
		if reflect.DeepEqual(o, n) {
			continue
		}
		c := FieldChange{Path: section + "." + k, Op: OpChange}
		if k == "to" {
			o, n = hideTarget(o), hideTarget(n)
		}
		if inOld {
			c.Old = showDomainValue(o)
		} else {
			c.Op = OpAdd
		}
		if inNew {
			c.New = showDomainValue(n)
		} else {
			c.Op = OpRemove
		}
		out = append(out, c)
	}
	return out
}

// hideTarget replaces a redirect target that may hold a credential.
func hideTarget(v any) any {
	s, ok := v.(string)
	if !ok || s == "" {
		return v
	}
	if looksSecret("redirect_to", s) {
		return "(hidden)"
	}
	u, err := url.Parse(s)
	if err != nil {
		return v
	}
	if u.User != nil {
		return "(hidden)"
	}
	for k, vals := range u.Query() {
		for _, q := range vals {
			if looksSecret(headerSecretKey(k), q) {
				return "(hidden)"
			}
		}
	}
	return v
}

// showDomainValue renders a section value, hiding credential headers set outside the files.
func showDomainValue(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case bool:
		return strconv.FormatBool(t)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case []any:
		parts := make([]string, len(t))
		for i, e := range t {
			parts[i] = showDomainValue(e)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case map[string]any:
		var name string
		for _, op := range []string{"set", "add"} {
			if n, ok := t[op].(string); ok {
				name = n
			}
		}
		parts := make([]string, 0, len(t))
		for _, k := range sortedKeys(t) {
			s := showDomainValue(t[k])
			if k == "to" {
				s = showDomainValue(hideTarget(t[k]))
			}
			if k == "value" && headerLooksSecret(name, s) {
				s = "(hidden)"
			}
			parts = append(parts, k+": "+s)
		}
		return "{" + strings.Join(parts, ", ") + "}"
	}
	return fmt.Sprint(v)
}

func (x *executor) writeDomain(ctx context.Context, app, host string, writes []domainWrite) error {
	for _, w := range writes {
		method := http.MethodPut
		if w.body == nil {
			method = http.MethodDelete
		}
		if err := x.do(ctx, method, domainPath(app, host, w.section), w.body, nil); err != nil {
			return fmt.Errorf("%s of domain %s: %w", w.section, host, err)
		}
	}
	return nil
}

// domainDocs emits a Domain document for each attached host that has any section configured.
func (e *exporter) domainDocs(ctx context.Context, a wireApp) error {
	for _, host := range sortedUnique(a.Domains) {
		live := &liveDomain{}
		for _, section := range domainSections {
			err := readDomainSection(ctx, e.d, a.Name, host, section, live)
			switch {
			case err == nil || IsNotFound(err) || IsUnavailable(err):
			case IsDenied(err):
				e.warns = append(e.warns, fmt.Sprintf("domain %s: %s is not readable with this token and was not exported", host, section))
			default:
				return fmt.Errorf("read %s of domain %s: %w", section, host, err)
			}
		}
		spec := map[string]any{"app": a.Name}
		if v := live.redirect; v != nil {
			if redirectTargetProblem(v.To) == "" && !looksSecret("redirect_to", v.To) {
				spec[sectionRedirect] = *v
			} else {
				e.warns = append(e.warns, fmt.Sprintf("domain %s: the redirect target may hold a credential and was not exported", host))
			}
		}
		if v := live.redirects; v != nil {
			spec[sectionRedirects] = *v
		}
		if v := live.headers; v != nil {
			if credentialHeader(*v) {
				e.warns = append(e.warns, fmt.Sprintf("domain %s: headers hold a credential and were not exported", host))
			} else {
				spec[sectionHeaders] = *v
			}
		}
		if len(spec) > 1 {
			e.docs = append(e.docs, outDoc{Version: SchemaVersion, Kind: KindDomain, Metadata: outMeta{Name: host}, Spec: spec})
		}
	}
	return nil
}

func credentialHeader(h domainHeaders) bool {
	for _, r := range append(append([]domainHeaderRule{}, h.Request...), h.Response...) {
		if _, name := r.opName(); r.Value != "" && headerLooksSecret(name, r.Value) {
			return true
		}
	}
	return false
}
