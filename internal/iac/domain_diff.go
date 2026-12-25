package iac

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// DomainWeakenReason starts the reason of a Domain change that removes or
// loosens a protection under allow_weaken, so reviewers and the audit can find it.
const DomainWeakenReason = "weakens a domain protection; allowed by allow_weaken"

// domainDiff is what one Domain document still has to change.
type domainDiff struct {
	changes []FieldChange
	writes  []domainWrite
	// loosened lists the sections that protect less than before.
	loosened []loosening
	// rootOnly names changed sections only a root caller may write.
	rootOnly []string
}

// loosening is one weakened section, with the values it was judged on.
type loosening struct {
	why     string
	changes []FieldChange
}

func reasonsOf(list []loosening) string {
	// ref: c3f01207ec5e
	out := make([]string, len(list))
	for i, l := range list {
		out[i] = l.why
	}
	return strings.Join(out, "; ")
}

// unplanned returns the loosenings the approved plan did not show with the same values.
func unplanned(now, planned []loosening) []loosening {
	return slices.DeleteFunc(slices.Clone(now), func(l loosening) bool {
		return slices.ContainsFunc(planned, func(p loosening) bool { return reflect.DeepEqual(l, p) })
	})
}

// Write order inside one Domain. A failure in between never leaves less protection than before.
const (
	writeGuard = iota
	writeOther
	writeLast
)

// put queues the writes of one section: protections first, clears and loosened sections last.
func (d *domainDiff) put(changes []FieldChange, writes []domainWrite, loosens loosensFunc, have, want map[string]any) {
	d.changes = append(d.changes, changes...)
	order, why := writeOther, ""
	if loosens != nil {
		why = loosens(have, want)
	}
	switch {
	case why == "" && protects(loosens, want):
		order = writeGuard
	case why != "":
		order = writeLast
	}
	if why != "" {
		d.loosened = append(d.loosened, loosening{why: why, changes: changes})
	}
	for _, w := range writes {
		w.order, w.loosens = order, why
		if w.body == nil {
			w.order = writeLast
		}
		d.writes = append(d.writes, w)
	}
}

func (d *domainDiff) touches(path string) bool {
	return slices.ContainsFunc(d.writes, func(w domainWrite) bool { return w.section == path })
}

type missingSecretError struct{ section, field, name string }

func (e *missingSecretError) Error() string {
	return fmt.Sprintf("%s.%s names secret %s, which has no value yet; supply it with the secret flag", e.section, e.field, e.name)
}

type secretLookup func(name string) (string, bool)

// readDomain reads the sections r manages. The host must already belong to app.
func readDomain(ctx context.Context, d Doer, app string, r *Resource) (*liveDomain, error) {
	live := &liveDomain{edge: map[string]map[string]any{}}
	var errs []error
	for _, section := range domainSections {
		if _, managed := r.Fields[section]; !managed {
			continue
		}
		if err := readDomainSection(ctx, d, app, r.Name, section, live); err != nil {
			errs = append(errs, fmt.Errorf("read %s of domain %s: %w", section, r.Name, err))
		}
	}
	for i := range edgeSections {
		sec := &edgeSections[i]
		if _, managed := r.Fields[sec.name]; !managed {
			continue
		}
		if err := readEdge(ctx, d, app, r.Name, sec, live); err != nil {
			errs = append(errs, fmt.Errorf("read %s of domain %s: %w", sec.name, r.Name, err))
		}
	}
	return live, errors.Join(errs...)
}

func readEdge(ctx context.Context, d Doer, app, host string, sec *edgeSection, out *liveDomain) error {
	var raw map[string]any
	if err := d.Do(ctx, http.MethodGet, domainPath(app, host, sec.path), nil, &raw); err != nil {
		return err
	}
	have, err := sec.live(raw)
	if err != nil {
		return err
	}
	if have != nil {
		out.edge[sec.name] = have
	}
	if sec.name == sectionShield {
		spec, _ := raw["spec"].(map[string]any)
		out.attackUntil = spec["under_attack_until"]
	}
	return nil
}

func diffEdge(sec *edgeSection, want map[string]any, live *liveDomain, secret secretLookup, d *domainDiff) error {
	have := live.edge[sec.name]
	if have == nil {
		have = sec.unset
	}
	if cleared(want) {
		if have == nil {
			return nil
		}
		want = nil
	}
	if have != nil && sec.align != nil {
		have = sec.align(have, want)
	}
	changes := flatChanges(sec.name, have, want)
	values, err := sec.secretValues(have, want, secret)
	if err != nil {
		return err
	}
	for _, field := range sortedKeys(sec.secrets) {
		if _, supplied := values[sec.secrets[field]]; supplied {
			changes = append(changes, FieldChange{Path: sec.name + "." + field + ".value", Op: OpChange, New: hiddenValue})
		}
	}
	if len(changes) == 0 {
		return nil
	}
	d.put(changes, sec.writes(have, want, values, live), sec.loosens, have, want)
	if sec.needsRoot {
		d.rootOnly = append(d.rootOnly, sec.name)
	}
	return nil
}

// secretValues returns the supplied values by API field. A missing value is
// fine only when the control plane already holds one and none was supplied.
func (sec *edgeSection) secretValues(have, want map[string]any, secret secretLookup) (map[string]any, error) {
	values := map[string]any{}
	var missing *missingSecretError
	for _, field := range sortedKeys(sec.secrets) {
		name := secretRefName(want, field)
		if name == "" {
			continue
		}
		if v, ok := secret(name); ok && v != "" {
			values[sec.secrets[field]] = v
		} else if missing == nil {
			missing = &missingSecretError{section: sec.name, field: field, name: name}
		}
	}
	stored := have != nil && have["mode"] == want["mode"]
	if missing != nil && (len(values) > 0 || !stored) {
		return nil, missing
	}
	return values, nil
}

func (sec *edgeSection) writes(have, want, values map[string]any, live *liveDomain) []domainWrite {
	if want == nil || sec.name == sectionTLS && want["mode"] != tlsCustom {
		return []domainWrite{{section: sec.path}}
	}
	if sec.name == sectionErrorPages {
		return errorPageWrites(sec.path, have, want)
	}
	var body map[string]any
	if sec.body != nil {
		body = sec.body(want)
	} else {
		body, _ = renameKeys(want, snakeName).(map[string]any)
	}
	for k, v := range values {
		body[k] = v
	}
	// Attack mode is a live action: a file never sets it and must not end it.
	if sec.name == sectionShield && live.attackUntil != nil {
		body["under_attack_until"] = live.attackUntil
	}
	return []domainWrite{{section: sec.path, body: body}}
}

func pagesByStatus(section map[string]any) map[string]map[string]any {
	list, _ := section["pages"].([]any)
	out := map[string]map[string]any{}
	for _, e := range list {
		if page, ok := e.(map[string]any); ok {
			out[strconv.Itoa(int(numberOf(page, "statusCode")))] = page
		}
	}
	return out
}

// errorPageWrites changes only the pages that differ, since the API takes one page per call.
func errorPageWrites(path string, have, want map[string]any) []domainWrite {
	old, next := pagesByStatus(have), pagesByStatus(want)
	var out []domainWrite
	for _, code := range sortedKeys(next) {
		if !reflect.DeepEqual(old[code], next[code]) {
			out = append(out, domainWrite{section: path, body: renameKeys(next[code], snakeName)})
		}
	}
	for _, code := range sortedKeys(old) {
		if _, keep := next[code]; !keep {
			out = append(out, domainWrite{section: path, query: "?status_code=" + code})
		}
	}
	return out
}

// textDigest stands in for page text, so a plan or drift report never prints content.
func textDigest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return fmt.Sprintf("%d bytes, sha256:%s", len(s), hex.EncodeToString(sum[:6]))
}
