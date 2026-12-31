// Package apicontract reduces an OpenAPI or Swagger JSON document to the shape
// of its operations and compares two of them. Only methods, paths, parameter
// and field names and status codes are kept: no examples, defaults, enum
// values or descriptions, so a stored contract holds no secret values.
package apicontract

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/telemetry"
)

const maxNameLen = 200

// ErrNotContract means the bytes are not an OpenAPI or Swagger JSON document.
var ErrNotContract = errors.New("not an OpenAPI or Swagger JSON document")

// Operation is one method on one path.
type Operation struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	// Required holds "query:name", "header:name", "cookie:name", "body" and "body:field".
	Required  []string `json:"required,omitempty"`
	Responses []string `json:"responses,omitempty"`
	// RequiredTruncated says required names were left out.
	RequiredTruncated bool `json:"required_truncated,omitempty"`
}

// Contract is the reduced document. Truncated says operations were left out.
type Contract struct {
	Operations []Operation `json:"operations"`
	Truncated  bool        `json:"truncated,omitempty"`
}

// Partial says something was left out, so a comparison may miss changes.
func (c Contract) Partial() bool {
	// ref: 6534ca4b3934
	return c.Truncated || slices.ContainsFunc(c.Operations, func(o Operation) bool { return o.RequiredTruncated })
}

// Change kinds.
const (
	EndpointRemoved = "endpoint_removed"
	EndpointAdded   = "endpoint_added"
	RequiredAdded   = "required_added"
	RequiredRemoved = "required_removed"
	ResponseRemoved = "response_removed"
	ResponseAdded   = "response_added"
)

// Change is one difference. Detail is a parameter name or status code.
type Change struct {
	Kind     string `json:"kind"`
	Method   string `json:"method"`
	Path     string `json:"path"`
	Detail   string `json:"detail,omitempty"`
	Breaking bool   `json:"breaking"`
}

var methods = []string{"delete", "get", "head", "options", "patch", "post", "put", "trace"}

type object = map[string]json.RawMessage

type param struct {
	Ref      string  `json:"$ref"`
	Name     string  `json:"name"`
	In       string  `json:"in"`
	Required bool    `json:"required"`
	Schema   *schema `json:"schema"`
}

type schema struct {
	Ref      string          `json:"$ref"`
	Required json.RawMessage `json:"required"`
}

type requestBody struct {
	Ref      string `json:"$ref"`
	Required bool   `json:"required"`
	Content  map[string]struct {
		Schema *schema `json:"schema"`
	} `json:"content"`
}

type document struct {
	OpenAPI     string             `json:"openapi"`
	Swagger     string             `json:"swagger"`
	Paths       map[string]object  `json:"paths"`
	Parameters  map[string]param   `json:"parameters"`
	Definitions map[string]*schema `json:"definitions"`
	Components  struct {
		Parameters    map[string]param       `json:"parameters"`
		Schemas       map[string]*schema     `json:"schemas"`
		RequestBodies map[string]requestBody `json:"requestBodies"`
	} `json:"components"`
}

// Limits bound one Parse. Every field must be positive.
type Limits struct {
	MaxOperations int
	// MaxRequired is per operation, MaxNames is for the whole document.
	MaxRequired int
	MaxNames    int
}

// names are a schema's required fields, cleaned and cut to the limit.
type names struct {
	list []string
	cut  bool
}

type parser struct {
	document
	lim   Limits
	clean func(string) string
	// fields is keyed by schema, so one shared by many operations is read once.
	fields map[*schema]names
	left   int
}

// required collects one operation's names within the limits.
type required struct {
	seen map[string]struct{}
	cut  bool
}

// cut bounds the cost of masking a huge name. It leaves more than is kept, so a
// secret at the end of a stored name is still seen whole.
func cut(s string) string { return s[:min(len(s), 4*maxNameLen)] }

func (p *parser) name(s string) string {
	s = p.clean(cut(s))
	return s[:min(len(s), maxNameLen)]
}

func (p *parser) add(r *required, name string) {
	if _, ok := r.seen[name]; ok || r.cut {
		return
	}
	if len(r.seen) >= p.lim.MaxRequired || p.left <= 0 {
		r.cut = true
		return
	}
	r.seen[name] = struct{}{}
	p.left--
}

// Parse reduces raw within lim. Shared schemas are resolved once, so a small
// document cannot expand into a huge result. clean is applied to every string
// taken from the document. It returns ctx's error when ctx ends first.
func Parse(ctx context.Context, raw []byte, lim Limits, clean func(string) string) (Contract, error) {
	p := parser{lim: lim, clean: clean, fields: map[*schema]names{}, left: lim.MaxNames}
	if err := json.Unmarshal(raw, &p.document); err != nil || (p.OpenAPI == "" && p.Swagger == "") || p.Paths == nil {
		return Contract{}, ErrNotContract
	}
	out := Contract{Operations: []Operation{}}
walk:
	for _, path := range slices.Sorted(maps.Keys(p.Paths)) {
		item := p.Paths[path]
		var shared []param
		_ = json.Unmarshal(item["parameters"], &shared)
		for _, m := range methods {
			raw, ok := item[m]
			if !ok {
				continue
			}
			if err := ctx.Err(); err != nil {
				return Contract{}, err
			}
			if len(out.Operations) >= lim.MaxOperations {
				out.Truncated = true
				break walk
			}
			if o, ok := p.operation(m, path, raw, shared); ok {
				out.Operations = append(out.Operations, o)
			}
		}
	}
	slices.SortStableFunc(out.Operations, func(a, b Operation) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Method, b.Method))
	})
	// Paths that differ only in a masked segment are one operation.
	out.Operations = slices.CompactFunc(out.Operations, func(a, b Operation) bool {
		return a.Path == b.Path && a.Method == b.Method
	})
	return out, nil
}

func (p *parser) operation(method, path string, raw json.RawMessage, shared []param) (Operation, bool) {
	var op struct {
		Parameters  []param      `json:"parameters"`
		RequestBody *requestBody `json:"requestBody"`
		Responses   object       `json:"responses"`
	}
	if err := json.Unmarshal(raw, &op); err != nil {
		return Operation{}, false
	}
	o := Operation{Method: strings.ToUpper(method), Path: p.name(telemetry.MaskPathIDs(p.clean(path)))}
	req := required{seen: map[string]struct{}{}}
	for _, list := range [][]param{shared, op.Parameters} {
		for _, v := range list {
			p.addParam(&req, v)
		}
	}
	if op.RequestBody != nil {
		p.addBody(&req, *op.RequestBody)
	}
	o.Required, o.RequiredTruncated = slices.Sorted(maps.Keys(req.seen)), req.cut
	for code := range op.Responses {
		if !strings.HasPrefix(code, "x-") {
			o.Responses = append(o.Responses, p.name(code))
		}
	}
	slices.Sort(o.Responses)
	return o, true
}

func refName(ref string) string { return ref[strings.LastIndex(ref, "/")+1:] }

func (p *parser) addParam(r *required, v param) {
	if v.Ref != "" {
		if c, ok := p.Components.Parameters[refName(v.Ref)]; ok {
			v = c
		} else {
			v = p.Parameters[refName(v.Ref)]
		}
	}
	switch {
	case r.cut || !v.Required || v.In == "path":
	case v.In == "body":
		p.add(r, "body")
		p.addFields(r, v.Schema)
	default:
		p.add(r, p.name(cut(v.In)+":"+cut(v.Name)))
	}
}

func (p *parser) addBody(r *required, b requestBody) {
	if b.Ref != "" {
		b = p.Components.RequestBodies[refName(b.Ref)]
	}
	if !b.Required {
		return
	}
	p.add(r, "body")
	if c, ok := b.Content["application/json"]; ok {
		p.addFields(r, c.Schema)
	}
}

func (p *parser) addFields(r *required, s *schema) {
	if s != nil && s.Ref != "" {
		if c, ok := p.Components.Schemas[refName(s.Ref)]; ok {
			s = c
		} else {
			s = p.Definitions[refName(s.Ref)]
		}
	}
	if s == nil {
		return
	}
	f, ok := p.fields[s]
	if !ok {
		if json.Unmarshal(s.Required, &f.list) != nil {
			f.list = nil
		}
		slices.Sort(f.list)
		f.list = slices.Compact(f.list)
		f.cut = len(f.list) > p.lim.MaxRequired
		f.list = slices.Clone(f.list[:min(len(f.list), p.lim.MaxRequired)])
		for i := range f.list {
			f.list[i] = p.name("body:" + f.list[i])
		}
		p.fields[s] = f
	}
	for _, name := range f.list {
		if r.cut {
			return
		}
		p.add(r, name)
	}
	r.cut = r.cut || f.cut
}

var pathParam = regexp.MustCompile(`\{[^}]*\}`)

// key ignores what a path parameter is called, which callers never see.
func key(o Operation) string { return o.Method + " " + pathParam.ReplaceAllString(o.Path, "{}") }

// missing lists what is in want and not in have.
func missing(want, have []string) []string {
	set := make(map[string]struct{}, len(have))
	for _, h := range have {
		set[h] = struct{}{}
	}
	var out []string
	for _, w := range want {
		if _, ok := set[w]; !ok {
			out = append(out, w)
		}
	}
	return out
}

// Diff lists what changed between two contracts, breaking changes first. A
// truncated side cannot prove that something is missing from it.
func Diff(from, to Contract) []Change {
	old, cur := map[string]Operation{}, map[string]Operation{}
	for _, o := range from.Operations {
		old[key(o)] = o
	}
	for _, o := range to.Operations {
		cur[key(o)] = o
	}
	out := []Change{}
	add := func(kind string, o Operation, detail string, breaking bool) {
		out = append(out, Change{Kind: kind, Method: o.Method, Path: o.Path, Detail: detail, Breaking: breaking})
	}
	for k, a := range old {
		b, ok := cur[k]
		if !ok {
			if !to.Truncated {
				add(EndpointRemoved, a, "", true)
			}
			continue
		}
		if !a.RequiredTruncated {
			for _, r := range missing(b.Required, a.Required) {
				add(RequiredAdded, b, r, true)
			}
		}
		if !b.RequiredTruncated {
			for _, r := range missing(a.Required, b.Required) {
				add(RequiredRemoved, b, r, false)
			}
		}
		for _, c := range missing(a.Responses, b.Responses) {
			add(ResponseRemoved, b, c, strings.HasPrefix(c, "2"))
		}
		for _, c := range missing(b.Responses, a.Responses) {
			add(ResponseAdded, b, c, false)
		}
	}
	for k, b := range cur {
		if _, ok := old[k]; !ok && !from.Truncated {
			add(EndpointAdded, b, "", false)
		}
	}
	slices.SortFunc(out, func(a, b Change) int {
		if a.Breaking != b.Breaking {
			if a.Breaking {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Method, b.Method), cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Detail, b.Detail))
	})
	return out
}
