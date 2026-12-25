package plugin

import (
	"encoding/json"
	"reflect"
	"regexp"
	"slices"

	"github.com/glincker/levelrail/internal/envredact"
	"github.com/glincker/levelrail/internal/envsensitive"
)

// SecretMarker stands for a stored value that is hidden. Sent back it keeps the stored value,
// so does an empty string, and null removes it.
const SecretMarker = "__unchanged_secret__" //nolint:gosec // G101: a placeholder for a hidden value, not a credential

var (
	secretName = regexp.MustCompile(`(?i)(secret|passw(or)?d|passphrase|token|api[_-]?key|private[_-]?key|access[_-]?key|client[_-]?key|credential|authorization|webhook[_-]?url|^key$)`)
	camelHump  = regexp.MustCompile(`([a-z0-9])([A-Z])`)
)

// plainKeywords say nothing about which values are secret and hold no further schema.
var plainKeywords = map[string]bool{
	"$schema": true, "$id": true, "$comment": true, "title": true, "description": true, "default": true, "examples": true,
	"type": true, "enum": true, "const": true, "pattern": true, "required": true, "readOnly": true, "deprecated": true,
	"minLength": true, "maxLength": true, "minimum": true, "maximum": true, "exclusiveMinimum": true, "exclusiveMaximum": true,
	"multipleOf": true, "minItems": true, "maxItems": true, "uniqueItems": true, "minProperties": true, "maxProperties": true,
}

// collectSecrets adds the paths a schema marks as secret. It returns false when the schema uses
// anything not followed here, because a secret may then be marked where nobody looked.
func collectSecrets(node map[string]any, path string, into map[string]bool) bool {
	// ref: d9e5a4e6922e
	complete := true
	marked := func() {
		if path == "" {
			complete = false
			return
		}
		into[path] = true
	}
	for keyword, v := range node {
		_, isBool := v.(bool)
		switch {
		case plainKeywords[keyword]:
		case keyword == "writeOnly", keyword == "x-secret", keyword == "secret":
			if v != false {
				marked()
			}
		case keyword == "format":
			if v == "password" {
				marked()
			}
		case keyword == "additionalProperties" && isBool, keyword == "items" && isBool:
		case keyword == "items":
			items, ok := v.(map[string]any)
			inner := map[string]bool{}
			if !ok || !collectSecrets(items, path, inner) {
				complete = false
			}
			if len(inner) > 0 {
				marked()
			}
		case keyword == "properties":
			props, ok := v.(map[string]any)
			if !ok {
				complete = false
			}
			for name, p := range props {
				if _, isBool := p.(bool); isBool {
					continue
				}
				child, ok := p.(map[string]any)
				if !ok || !collectSecrets(child, joinPath(path, name), into) {
					complete = false
				}
			}
		default:
			complete = false
		}
	}
	return complete
}

func joinPath(parent, name string) string {
	if parent == "" {
		return name
	}
	return parent + "." + name
}

// looksSecret judges a setting by its name and value alone.
func looksSecret(name, value string) bool {
	sensitive, _ := envredact.Classify(camelHump.ReplaceAllString(name, "${1}_${2}"), value, nil)
	return sensitive || secretName.MatchString(name) || envsensitive.URLCredentials(value)
}

// isSecret reports whether the schema or the name marks everything under path as secret.
func isSecret(path, name string, marked map[string]bool) bool {
	return marked[path] || looksSecret(name, "")
}

func scalarText(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	}
	return ""
}

// hidden replaces secret values with SecretMarker and collects their paths. Without a known
// schema every string and number is hidden, because a field it marks cannot be told apart yet.
func hidden(v any, path, name string, secret bool, s *configSchema, set *[]string) any {
	switch t := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, child := range t {
			p := joinPath(path, k)
			out[k] = hidden(child, p, k, secret || isSecret(p, k, s.secrets), s, set)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, child := range t {
			out[i] = hidden(child, path, "", secret, s, set)
		}
		return out
	case nil, bool:
		return v
	}
	if v == "" || (!secret && s.settled() && !looksSecret(name, scalarText(v))) {
		return v
	}
	if !slices.Contains(*set, path) {
		*set = append(*set, path)
	}
	return SecretMarker
}

func hasMarker(v any) bool {
	switch t := v.(type) {
	case map[string]any:
		for _, child := range t {
			if hasMarker(child) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(t, hasMarker)
	}
	return v == SecretMarker
}

// emptyValue is true for a setting that was never filled in. 0 and false are real values.
func emptyValue(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case string:
		return t == ""
	case map[string]any:
		return len(t) == 0
	case []any:
		return len(t) == 0
	}
	return false
}

// restoreMarkers puts stored values back where next holds the marker and drops nulls that remove
// a stored setting. shown is old as the caller saw it.
func restoreMarkers(old, shown, next any, path string) (any, error) {
	refused := func() error {
		return invalid("config field %q holds %s but has no stored value to keep, send the real value or leave it out", path, SecretMarker)
	}
	switch n := next.(type) {
	case map[string]any:
		o, _ := old.(map[string]any)
		sh, _ := shown.(map[string]any)
		for k, v := range n {
			was, stored := o[k]
			if v == nil && stored {
				delete(n, k)
				continue
			}
			restored, err := restoreMarkers(was, sh[k], v, joinPath(path, k))
			if err != nil {
				return nil, err
			}
			n[k] = restored
		}
		return n, nil
	case []any:
		if !hasMarker(n) {
			return n, nil
		}
		o, _ := old.([]any)
		sh, _ := shown.([]any)
		if len(o) == 0 {
			return nil, refused()
		}
		// Entries have no identity, so a hidden value is kept only where its entry is unchanged.
		same := len(o) == len(n) && len(sh) == len(n)
		for i := 0; same && i < len(n); i++ {
			if hasMarker(n[i]) {
				same = reflect.DeepEqual(sh[i], n[i])
				n[i] = o[i]
			}
		}
		if !same {
			return nil, invalid("config field %q: list entries with hidden values were changed, moved, added or removed. Send the real values of the whole list, or load the settings again", path)
		}
		return n, nil
	}
	if next != SecretMarker {
		return next, nil
	}
	if emptyValue(old) {
		return nil, refused()
	}
	return old, nil
}

// keepSecrets puts back hidden values a save left out or sent empty. Null still removes them.
func keepSecrets(old, next map[string]any, prefix string, secret bool, s *configSchema) {
	for k, was := range old {
		path := joinPath(prefix, k)
		inner := secret || isSecret(path, k, s.secrets)
		now, present := next[k]
		set := []string{}
		if hidden(was, path, k, inner, s, &set); len(set) == 0 {
			continue
		}
		group, isGroup := was.(map[string]any)
		sent, sentGroup := now.(map[string]any)
		switch {
		case isGroup && sentGroup:
			keepSecrets(group, sent, path, inner, s)
		case isGroup && !present && !inner:
			// Only the hidden part of an omitted group is kept.
			kept := map[string]any{}
			keepSecrets(group, kept, path, inner, s)
			next[k] = kept
		case !present || now == "":
			next[k] = was
		}
	}
}

// withoutMarkers drops the top level settings that still hold a marker.
func withoutMarkers(raw string) string {
	obj, err := decodeConfig([]byte(raw))
	if err != nil || !hasMarker(obj) {
		return raw
	}
	for k, v := range obj {
		if hasMarker(v) {
			delete(obj, k)
		}
	}
	b, err := json.Marshal(obj)
	if err != nil {
		return "{}"
	}
	return string(b)
}
