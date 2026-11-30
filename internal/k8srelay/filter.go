package k8srelay

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
)

const redacted = "[redacted]"

const lastApplied = "kubectl.kubernetes.io/last-applied-configuration"

var (
	reJWT    = regexp.MustCompile(`eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]*`)
	reBearer = regexp.MustCompile(`(?i)(bearer\s+)[A-Za-z0-9._~+/=-]{8,}`)
)

var tokenSuffixes = []string{"token", "password", "passwd", "secret", "apikey", "api_key", "credentials", "authorization", "privatekey", "private_key"}

// sensitiveKey reports whether a field name is token-like. References such as
// secretName or secretKeyRef do not end with these suffixes.
func sensitiveKey(k string) bool {
	k = strings.ToLower(k)
	for _, s := range tokenSuffixes {
		if strings.HasSuffix(k, s) {
			return true
		}
	}
	return false
}

// FilterJSON strips Secret data and redacts token-like fields from one JSON
// document. forceSecret treats the document as a Secret or SecretList even
// without a kind field. It fails closed: invalid JSON is an error.
func FilterJSON(body []byte, forceSecret bool) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, deny("response_trailing")
	}
	v = walk(v, forceSecret, forceSecret)
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(out.Bytes(), "\n"), nil
}

// FilterText redacts token shapes from log output. This is best effort: it
// catches common shapes only and cannot promise logs hold no secrets.
func FilterText(s string) string {
	s = reJWT.ReplaceAllString(s, redacted)
	return reBearer.ReplaceAllString(s, "${1}"+redacted)
}

// walk strips values in place. secret marks the current map as a Secret;
// secretItems marks list items (which carry no kind) as Secrets.
func walk(v any, secret, secretItems bool) any {
	switch x := v.(type) {
	case map[string]any:
		kind, _ := x["kind"].(string)
		isSecret := secret || kind == "Secret"
		isList := kind == "SecretList" || (secret && x["items"] != nil)
		if isSecret {
			stripSecret(x)
		}
		dropLastApplied(x)
		redactEnvPair(x)
		for k, child := range x {
			if s, ok := child.(string); ok {
				if s != "" && sensitiveKey(k) {
					x[k] = redacted
				} else {
					x[k] = FilterText(s)
				}
				continue
			}
			if isSecret && (k == "data" || k == "stringData") {
				continue
			}
			x[k] = walk(child, false, isList && k == "items")
		}
		return x
	case []any:
		for i := range x {
			x[i] = walk(x[i], secretItems, false)
		}
		return x
	}
	return v
}

func stripSecret(x map[string]any) {
	for _, k := range []string{"data", "stringData"} {
		if m, ok := x[k].(map[string]any); ok {
			for name := range m {
				m[name] = ""
			}
		}
	}
}

// dropLastApplied removes the client-side apply copy of the whole object,
// which repeats env values and Secret data on every kind.
func dropLastApplied(x map[string]any) {
	if md, ok := x["metadata"].(map[string]any); ok {
		if ann, ok := md["annotations"].(map[string]any); ok {
			delete(ann, lastApplied)
		}
	}
}

// redactEnvPair handles {"name":"DB_PASSWORD","value":"..."} entries.
func redactEnvPair(m map[string]any) {
	name, ok := m["name"].(string)
	if !ok || !sensitiveKey(name) {
		return
	}
	if v, ok := m["value"].(string); ok && v != "" {
		m["value"] = redacted
	}
}
