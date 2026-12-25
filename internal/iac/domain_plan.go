package iac

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/trafficpolicy"
)

// liveDomain is the live side of a Domain's sections; nil means not configured.
type liveDomain struct {
	redirect  *domainRedirect
	redirects *domainRedirects
	headers   *domainHeaders
	// edge holds the canonical form of every other configured section by name.
	edge map[string]map[string]any
	// attackUntil is the live end of attack mode, kept when shield is rewritten.
	attackUntil any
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
		live, err := readDomain(ctx, l.d, app, r)
		if err != nil {
			if err := l.st.note(r.Key(), err); err != nil {
				return err
			}
		}
		l.st.domains[r.Name] = live
	}
	return nil
}

// domainWrite is one API call: a nil body deletes.
type domainWrite struct {
	section, query string
	body           any
	order          int
	// loosens says what this write weakens, or "".
	loosens string
}

// domainSectionChanges compares each managed section with live and returns the writes still needed.
func domainSectionChanges(r *Resource, live *liveDomain, secret secretLookup) (domainDiff, error) {
	if live == nil {
		live = &liveDomain{}
	}
	var d domainDiff
	for i := range edgeSections {
		sec := &edgeSections[i]
		if want, managed := r.Fields[sec.name].(map[string]any); managed {
			if err := diffEdge(sec, want, live, secret, &d); err != nil {
				return domainDiff{}, err
			}
		}
	}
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
				return domainDiff{}, err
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
				return domainDiff{}, err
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
				return domainDiff{}, err
			}
			clearing, configured = v.Clear, live.headers != nil
			want, body = v, v.policy()
			if configured {
				have = *live.headers
			} else {
				have = domainHeaders{}
			}
		}
		if clearing && !configured || !clearing && reflect.DeepEqual(toMap(want), toMap(have)) {
			continue
		}
		var old, next map[string]any
		if configured {
			old = toMap(have)
		}
		write := domainWrite{section: section}
		if !clearing {
			next, write.body = toMap(want), body
		}
		d.put(flatChanges(section, old, next), []domainWrite{write}, domainLoosens[section], old, next)
	}
	slices.SortStableFunc(d.writes, func(a, b domainWrite) int { return a.order - b.order })
	return d, nil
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
		o, n = safeDomainValue(k, o), safeDomainValue(k, n)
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

// safeDomainValue hides credentials in addresses and reduces page text to a digest.
func safeDomainValue(key string, v any) any {
	switch key {
	case "to", "url", "redirectUrl", "authUrl":
		return hideTarget(v)
	case "body":
		if s, ok := v.(string); ok {
			return textDigest(s)
		}
	}
	return v
}

// hideTarget replaces an address that may hold a credential.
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
		for _, op := range []string{"set", "add", "name"} {
			if n, ok := t[op].(string); ok {
				name = n
			}
		}
		parts := make([]string, 0, len(t))
		for _, k := range sortedKeys(t) {
			s := showDomainValue(safeDomainValue(k, t[k]))
			if k == "value" && headerLooksSecret(name, s) {
				s = "(hidden)"
			}
			parts = append(parts, k+": "+s)
		}
		return "{" + strings.Join(parts, ", ") + "}"
	}
	return fmt.Sprint(v)
}

// writeDomain sends the writes in order and stops at the first failure. guarded is
// false only while a protection is still missing.
func (x *executor) writeDomain(ctx context.Context, app, host string, writes []domainWrite) (guarded bool, err error) {
	for _, w := range writes {
		method := http.MethodPut
		if w.body == nil {
			method = http.MethodDelete
		}
		if err := x.do(ctx, method, domainPath(app, host, w.section)+w.query, w.body, nil); err != nil {
			return w.order != writeGuard, fmt.Errorf("%s of domain %s: %w", w.section, host, err)
		}
		if w.loosens != "" {
			x.weakened = append(x.weakened, w.loosens)
		}
	}
	return true, nil
}

// domainDocs emits a Domain document for each attached host that has any section configured.
func (e *exporter) domainDocs(ctx context.Context, a wireApp) error {
	for _, host := range sortedUnique(a.Domains) {
		if e.opts.Domain != "" && host != e.opts.Domain {
			continue
		}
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
		if err := e.edgeSpec(ctx, a, host, spec); err != nil {
			return err
		}
		if len(spec) > 1 || e.opts.Domain != "" {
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
