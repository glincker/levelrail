package api

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/importplan"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

// bootOutboundKey marks plain settings that can carry a key or the address of a real service.
var bootOutboundKey = regexp.MustCompile(`(?i)(webhook|smtp|mail|_key$)`)

// envRehearsalUnmaskedKeys adds to the variables whose values may show in the output.
const envRehearsalUnmaskedKeys = "APP_MIGRATION_REHEARSAL_UNMASKED_KEYS"

var bootUnmaskedKeys = []string{"APP_ENV", "ENVIRONMENT", "HOST", "LANG", "LOG_LEVEL", "NODE_ENV", "PORT", "RACK_ENV", "RAILS_ENV", "TZ"}

// bootMasker hides every value that is not on the allowlist, set in the container or not.
func bootMasker(env map[string]string, svc *store.DesiredService, database string) *secretmask.Registry {
	allowed := map[string]bool{}
	for _, k := range append(strings.Split(os.Getenv(envRehearsalUnmaskedKeys), ","), bootUnmaskedKeys...) {
		allowed[strings.TrimSpace(k)] = true
	}
	// The copy's own name, port and database name are not secrets.
	for k, ref := range databaseEnvRefs(svc) {
		if ref.Database == database && !isSecretDatabaseField(ref.Field) {
			allowed[k] = true
		}
	}
	reg := secretmask.New()
	for _, values := range []map[string]string{env, svc.Env} {
		for k, v := range values {
			if allowed[k] {
				continue
			}
			reg.Add(v)
			if u, err := url.Parse(v); err == nil && u.User != nil {
				if pw, ok := u.User.Password(); ok {
					reg.Add(pw)
					reg.Add(url.QueryEscape(pw))
				}
			}
		}
	}
	return reg
}

// bootCopy is how the booted release reaches the restored copy.
type bootCopy struct {
	host     string
	database string
	password string
	// liveHosts are names of the live database, which no variable may carry.
	liveHosts []string
}

type bootEnv struct {
	env map[string]string
	// placeholders hold a random value in place of a secret, and left are not set at all.
	placeholders []string
	left         []string
}

func (c bootCopy) value(field string) (string, bool) {
	// ref: ab474c97a179
	switch field {
	case "host":
		return c.host, true
	case "port":
		return "5432", true
	case "database", "username":
		return c.database, true
	case "password":
		return c.password, true
	case "url", "read_url":
		u := url.URL{Scheme: "postgres", User: url.UserPassword(c.database, c.password), Host: net.JoinHostPort(c.host, "5432"), Path: "/" + c.database, RawQuery: "sslmode=disable"}
		return u.String(), true
	}
	return "", false
}

// buildBootEnv builds the whole environment from the app's declarations, so no resolved live value is
// ever read: variables of database get the copy, secrets get random values, everything else that is
// plainly not a credential is kept. It returns a refusal when nothing points at the copy.
func buildBootEnv(svc *store.DesiredService, database string, c bootCopy, skip []string) (bootEnv, string, error) {
	out := bootEnv{env: map[string]string{}}
	linked := databaseEnvRefs(svc)
	for k, v := range svc.Env {
		if _, ok := linked[k]; ok {
			continue
		}
		// A plain URL is dropped whole: its path or query can be the credential.
		if rehearsalSecretKey.MatchString(k) || importplan.KeyLooksSecret(k) || bootOutboundKey.MatchString(k) || strings.Contains(v, "://") ||
			secretmask.Mask(v) != v || hasHostToken(v, c.liveHosts) {
			out.left = append(out.left, k)
			continue
		}
		out.env[k] = v
	}
	placeholder := func(k string) error {
		b := make([]byte, 32)
		if _, err := rand.Read(b); err != nil {
			return fmt.Errorf("generate placeholder: %w", err)
		}
		out.env[k] = hex.EncodeToString(b)
		out.placeholders = append(out.placeholders, k)
		return nil
	}
	for _, s := range svc.SecretEnv {
		if err := placeholder(s.Name); err != nil {
			return out, "", err
		}
	}
	for k := range svc.VaultEnv {
		if err := placeholder(k); err != nil {
			return out, "", err
		}
	}
	carriesCopy := false
	for k, ref := range linked {
		delete(out.env, k)
		v, ok := c.value(ref.Field)
		if ref.Database != database || !ok {
			out.left = append(out.left, k)
			continue
		}
		out.env[k] = v
		carriesCopy = carriesCopy || ref.Field == "host" || ref.Field == "url" || ref.Field == "read_url"
	}
	for _, k := range skip {
		if ref, ok := linked[k]; ok && ref.Database == database && (ref.Field == "host" || ref.Field == "url") {
			return out, "skip_env cannot leave out " + k + ", which gives the release the address of the copy", nil
		}
		delete(out.env, k)
	}
	slices.Sort(out.left)
	slices.Sort(out.placeholders)
	if !carriesCopy {
		return out, "no variable gives the release the address of the copy; link the database to the app with a url or host variable", nil
	}
	return out, "", nil
}

// note says what differs from the live settings, by name only.
func (e bootEnv) note() string {
	var parts []string
	if len(e.placeholders) > 0 {
		parts = append(parts, "random values stood in for: "+strings.Join(e.placeholders, ", "))
	}
	if len(e.left) > 0 {
		parts = append(parts, "not set: "+strings.Join(e.left, ", "))
	}
	return strings.Join(parts, "; ")
}
