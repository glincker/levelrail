package api

import (
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/secretmask"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const minRehearsalSecretLen = 8

// rehearsalPlainDatabaseKey matches database settings that name no server, such as DB_NAME or PGUSER.
var rehearsalPlainDatabaseKey = regexp.MustCompile(`(?i)(NAME|USER|USERNAME|DATABASE|SCHEMA|SSLMODE|ADAPTER|DRIVER|CONNECTION|DIALECT|ENGINE|PREFIX|CHARSET|ENCODING|TIMEZONE)$`)

var rehearsalSecretKey = regexp.MustCompile(`(?i)(pass(word|wd)?|secret|token|api_?key|private_?key|credential|dsn|auth)`)

// rehearsalIdentity is what tells the live database and its copy apart in a variable.
type rehearsalIdentity struct {
	liveHosts    []string
	livePassword string
	copyHosts    []string
	// copyName is the one linked database that is not live.
	copyName string
}

// checkedRehearsalEnv drops the skipped variables from spec and returns every value the container
// will read, so a value delivered as a file is checked and masked like a variable.
func checkedRehearsalEnv(spec *docker.ContainerSpec, skip []string) map[string]string {
	for _, k := range skip {
		delete(spec.Env, k)
	}
	values := make(map[string]string, len(spec.Env)+len(spec.SecretFiles))
	maps.Copy(values, spec.Env)
	var files []docker.SecretFile
	for _, f := range spec.SecretFiles {
		pointer := f.Name + "_FILE"
		// Only the path this delivery set, never a variable of the app that has the same name.
		own := spec.Env[pointer] == docker.SecretFilePath(f.Name)
		if own {
			delete(values, pointer)
		}
		if slices.Contains(skip, f.Name) {
			if own {
				delete(spec.Env, pointer)
			}
			continue
		}
		values[f.Name] = string(f.Value)
		files = append(files, f)
	}
	spec.SecretFiles = files
	return values
}

// checkRehearsalEnv drops the skipped variables from env and returns a refusal, or "" when no variable
// can name the live database. The isolated network already blocks it; this catches the mistake by name.
func checkRehearsalEnv(env map[string]string, svc store.DesiredService, id rehearsalIdentity, skip []string) string {
	for _, k := range skip {
		delete(env, k)
	}
	linked := databaseEnvRefs(&svc)
	var live, other, unknown []string
	carriesCopy := false
	for k, v := range env {
		ref, isLinked := linked[k]
		if isLinked && ref.Database != id.copyName {
			other = append(other, k)
			continue
		}
		if hasHostToken(v, id.liveHosts) || (len(id.livePassword) >= minRehearsalSecretLen && strings.Contains(v, id.livePassword)) {
			live = append(live, k)
			continue
		}
		if hasHostToken(v, id.copyHosts) {
			carriesCopy = true
			continue
		}
		if !isLinked && mayNameDatabaseServer(k, v) {
			unknown = append(unknown, k)
		}
	}
	slices.Sort(live)
	slices.Sort(other)
	slices.Sort(unknown)
	switch {
	case len(live) > 0:
		return "these variables still point at the live database: " + strings.Join(live, ", ") + ". Link them to the database instead, or leave them out with skip_env"
	case len(other) > 0:
		return "these variables give access to another linked database, which is live and not copied: " + strings.Join(other, ", ") + ". Leave them out with skip_env if the migration does not need them"
	case len(unknown) > 0:
		return "these variables may point at a live database: " + strings.Join(unknown, ", ") + ". Leave them out with skip_env if the migration does not need them"
	case !carriesCopy:
		return "no variable gives the migration the address of the copy; link the database to the app with a url or host variable"
	}
	return ""
}

// mayNameDatabaseServer is true unless the value clearly holds no address.
func mayNameDatabaseServer(key, value string) bool {
	v := strings.TrimSpace(value)
	if v == "" || !appspec.IsDatabaseEnv(key, value) {
		return false
	}
	if _, err := strconv.ParseFloat(v, 64); err == nil {
		return false
	}
	if _, err := strconv.ParseBool(v); err == nil {
		return false
	}
	return !rehearsalPlainDatabaseKey.MatchString(key) || strings.ContainsAny(v, ":/@=")
}

// hasHostToken finds a host name that is not part of a longer name, so db-main does not match db-main-2.
func hasHostToken(value string, hosts []string) bool {
	low := strings.ToLower(value)
	for _, h := range hosts {
		h = strings.ToLower(h)
		if h == "" {
			continue
		}
		for from := 0; ; {
			i := strings.Index(low[from:], h)
			if i < 0 {
				break
			}
			start, end := from+i, from+i+len(h)
			if (start == 0 || !hostByte(low[start-1])) && (end == len(low) || !hostByte(low[end])) {
				return true
			}
			from = start + 1
		}
	}
	return false
}

func hostByte(c byte) bool {
	return c == '-' || c == '_' || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
}

// rehearsalMasker hides every value of env that did not come from a plain setting of the app.
func rehearsalMasker(env map[string]string, svc store.DesiredService) *secretmask.Registry {
	reg := secretmask.New()
	linked := databaseEnvRefs(&svc)
	for k, v := range env {
		if ref, ok := linked[k]; ok && !isSecretDatabaseField(ref.Field) {
			continue
		}
		if u, err := url.Parse(v); err == nil && u.User != nil {
			if pw, ok := u.User.Password(); ok {
				reg.Add(pw)
				reg.Add(url.QueryEscape(pw))
			}
		}
		if plain, ok := svc.Env[k]; ok && plain == v && !rehearsalSecretKey.MatchString(k) {
			continue
		}
		reg.Add(v)
	}
	return reg
}
