package platformimport

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/glincker/levelrail/internal/lazyre"
)

// redactedValue replaces every string that is not on the safe list.
const redactedValue = "redacted"

// safeStrings is the only way a string survives: the field and the exact value must both be listed.
var safeStrings = map[string][]string{
	"build_pack":         {"nixpacks", "static", "dockerfile", "dockercompose", "dockerimage", "railpack"},
	"buildType":          {"dockerfile", "heroku_buildpacks", "paketo_buildpacks", "nixpacks", "static", "railpack"},
	"sourceType":         {"github", "gitlab", "bitbucket", "gitea", "git", "docker", "drop", "raw"},
	"health_check_type":  {"http", "cmd"},
	"type":               {"web", "worker", "cron", "static_site", "web_service", "private_service", "background_worker", "cron_job", "volume", "bind", "file", "plain", "secret", "encrypted", "sensitive", "system", "git", "github", "gitlab", "bitbucket", "traefik", "caddy", "none"},
	"framework":          {"nextjs", "vite", "remix", "astro", "nuxtjs", "svelte", "create-react-app"},
	"runtime":            {"docker", "node", "python", "go", "ruby", "rust", "elixir", "image", "static"},
	"env":                {"docker", "node", "python", "go", "ruby", "rust", "elixir", "image", "static"},
	"suspended":          {"suspended", "not_suspended"},
	"autoDeploy":         {"yes", "no"},
	"verificationStatus": {"verified", "unverified"},
}

var safeBools = []string{"enabled", "is_reachable", "is_build_server", "is_public", "health_check_enabled", "save_s3",
	"is_preview", "is_shown_once", "is_build_time", "is_buildtime", "is_directory", "is_http_basic_auth_enabled",
	"is_preview_deployments_enabled", "autoDeploy", "cleanCache", "isPreviewDeploymentsActive", "notExposeAsWebApp",
	"hasPersistentData", "forceSsl", "websocketSupport", "generateValue"}

var safeInts = []string{"replicas", "instanceCount", "quantity", "numInstances", "containerHttpPort", "sizeGB", "diskSizeGB",
	"health_check_interval", "health_check_timeout", "health_check_retries", "previewLimit", "status"}

const safeIntMax = 100000

// fieldWords are the words an unknown field name may be built from. Anything else, a person's
// name included, is withheld.
const fieldWords = `id ids uuid uid name names type kind status state description created updated deleted at on by is has
can use enable enabled disable disabled active count number num size bytes limit limits min max default custom auto
manual public private internal external url uri path dir directory file files storage storages volume volumes mount
mounts port ports host hostname domain domains fqdn ip address network networks server servers service services
app apps application applications database databases db project projects environment environments env envs variable
variables var vars secret secrets key keys token tokens password label labels header headers config configuration
settings setting options option source target destination build builder pack image images registry tag tags docker
dockerfile compose raw git repo repository branch commit sha ref deploy deployment deployments command commands
install start stop run pre post health check checks interval timeout retries retry period delay memory cpu cpus swap
reservation swappiness shares cron schedule scheduled task tasks backup backups frequency retention s3 bucket region
team owner user users group role plan version engine mode strategy policy rule rules redirect redirects proxy ssl tls
https http force websocket support preview previews pull request webhook webhooks manual github gitlab bitbucket gitea
log logs drain metrics notification notifications provider providers email slack discord telegram replica replicas
instance instances container containers node nodes cluster swarm resource resources base publish output root static
runtime framework language stack process formation addon addons release releases disk persistent maintenance reachable
usable timezone time zone expires expiry last next first total data meta metadata info cursor pagination page value
values content real shown once buildtime auth basic security certificate cert wildcard length priority weight new old current`

var fieldNameRe = lazyre.New(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)

type redactor struct {
	vocab, known map[string]bool
	withheld     int
}

func newRedactor(routes []recordRoute, keep []string) *redactor {
	// ref: f3e8ceda2dfd
	r := &redactor{vocab: map[string]bool{}, known: map[string]bool{}}
	for _, w := range strings.Fields(fieldWords) {
		r.vocab[w] = true
	}
	for _, k := range keep {
		r.known[k] = true
	}
	seen := map[reflect.Type]bool{}
	var walk func(reflect.Type)
	walk = func(t reflect.Type) {
		if t = shapeType(t); t == nil || seen[t] {
			return
		}
		seen[t] = true
		switch t.Kind() {
		case reflect.Slice, reflect.Array, reflect.Map:
			walk(t.Elem())
		case reflect.Struct:
			for name, ft := range jsonFields(t) {
				r.known[name] = true
				walk(ft)
			}
		}
	}
	for _, rt := range routes {
		walk(rt.typ)
	}
	return r
}

func keyWords(key string) []string {
	var words []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			words = append(words, strings.ToLower(string(cur)))
			cur = nil
		}
	}
	runes := []rune(key)
	for i, c := range runes {
		if c == '_' {
			flush()
			continue
		}
		if unicode.IsUpper(c) && i > 0 && (unicode.IsLower(runes[i-1]) || (i+1 < len(runes) && unicode.IsLower(runes[i+1]))) {
			flush()
		}
		cur = append(cur, c)
	}
	flush()
	return words
}

// dataKeyed reports a field whose child keys are likely user data, such as variable or label names.
func dataKeyed(name string) bool {
	for _, w := range keyWords(name) {
		switch w {
		case "env", "envs", "var", "vars", "variable", "variables", "label", "labels", "secret", "secrets", "header", "headers", "config":
			return true
		}
	}
	return false
}

func (r *redactor) keyAllowed(key string, strict bool) bool {
	if !fieldNameRe.MatchString(key) {
		return false
	}
	if r.known[key] {
		return true
	}
	if strict || strings.ToUpper(key) == key {
		return false
	}
	words := keyWords(key)
	for _, w := range words {
		if !r.vocab[w] {
			return false
		}
	}
	return len(words) > 0
}

// value returns a copy of v that keeps types and approved field names only.
func (r *redactor) value(v any, t reflect.Type, field string, strict bool, depth int) any {
	if depth > 32 {
		return nil
	}
	t = shapeType(t)
	switch x := v.(type) {
	case map[string]any:
		var fields map[string]reflect.Type
		isMap := t != nil && t.Kind() == reflect.Map
		if t != nil && t.Kind() == reflect.Struct {
			fields = jsonFields(t)
		}
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := map[string]any{}
		n := 0
		for _, k := range keys {
			var ct reflect.Type
			known := false
			if isMap {
				ct = t.Elem()
			} else {
				_, ct, known = lookupField(fields, k)
			}
			childStrict := strict || (!known && dataKeyed(k))
			name := k
			if isMap || (!known && !r.keyAllowed(k, strict)) {
				n++
				name = fmt.Sprintf("redacted_key_%d", n)
				r.withheld++
				childStrict = true
			}
			safeField := name
			if isMap || name != k {
				safeField = ""
			}
			out[name] = r.value(x[k], ct, safeField, childStrict, depth+1)
		}
		return out
	case []any:
		var et reflect.Type
		if t != nil && (t.Kind() == reflect.Slice || t.Kind() == reflect.Array) {
			et = t.Elem()
		}
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = r.value(e, et, field, strict, depth+1)
		}
		return out
	case string:
		if x == "" || slices.Contains(safeStrings[field], x) {
			return x
		}
		return redactedValue
	case bool:
		return x && slices.Contains(safeBools, field)
	case json.Number:
		if strings.ContainsAny(x.String(), ".eE") {
			return json.Number("0.5")
		}
		if i, err := x.Int64(); err == nil && i >= 0 && i <= safeIntMax && slices.Contains(safeInts, field) {
			return x
		}
		return json.Number("0")
	default:
		return nil
	}
}

func jsonKind(v any) string {
	switch x := v.(type) {
	case map[string]any:
		return "object"
	case []any:
		return "array"
	case string:
		return "string"
	case bool:
		return "bool"
	case json.Number:
		if strings.ContainsAny(x.String(), ".eE") {
			return "float"
		}
		return "number"
	default:
		return "null"
	}
}

func signature(v any, path string, into map[string]bool) {
	into[path+":"+jsonKind(v)] = true
	switch x := v.(type) {
	case map[string]any:
		for k, c := range x {
			signature(c, path+"."+k, into)
		}
	case []any:
		for _, c := range x {
			signature(c, path+"[]", into)
		}
	}
}

// addsShape records v's field paths and types and reports whether any was new.
func addsShape(v any, path string, seen map[string]bool) bool {
	sig := map[string]bool{}
	signature(v, path, sig)
	added := false
	for k := range sig {
		if !seen[k] {
			seen[k], added = true, true
		}
	}
	return added
}

// trimArrays keeps the first keep elements of each array plus any that show a new shape.
func trimArrays(v any, keep, hard int) any {
	switch x := v.(type) {
	case map[string]any:
		for k, c := range x {
			x[k] = trimArrays(c, keep, hard)
		}
		return x
	case []any:
		seen := map[string]bool{}
		out := []any{}
		for _, c := range x {
			c = trimArrays(c, keep, hard)
			if added := addsShape(c, "", seen); (len(out) < keep || added) && len(out) < hard {
				out = append(out, c)
			}
		}
		return out
	default:
		return v
	}
}
