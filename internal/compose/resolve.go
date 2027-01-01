package compose

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// UnresolvedVar is one SERVICE_ token ResolveMagicVars couldn't resolve:
// not a generatable kind, and no bash-style ${...:-default} fallback.
type UnresolvedVar struct {
	Service string
	EnvKey  string
	Token   string
}

func (u UnresolvedVar) String() string {
	return fmt.Sprintf("service %q: env %q: %s", u.Service, u.EnvKey, u.Token)
}

// ResolveMagicVars scans every service's environment and command for
// SERVICE_ placeholders, mutating f in place: a token with a bash-style
// default substitutes that default as a literal value; a generatable.
func ResolveMagicVars(
	f *File,
	generate func(kind, key string, length int) (string, error),
	persist func(serviceKey, envKey, value string) error,
) (secretEnv map[string][]string, unresolved []UnresolvedVar, err error) {
	return resolveMagicVars(f, generate, persist, true)
}

// resolveMagicVars is ResolveMagicVars with the generic ${VAR:-default}
// pass switchable, so a test can compare against the SERVICE_-only result.
func resolveMagicVars(
	f *File,
	generate func(kind, key string, length int) (string, error),
	persist func(serviceKey, envKey, value string) error,
	interpolate bool,
) (secretEnv map[string][]string, unresolved []UnresolvedVar, err error) {
	secretEnv = make(map[string][]string)
	generated := make(map[string]string)

	for _, svcKey := range sortedServiceNames(f) {
		svc := f.Services[svcKey]
		changed := false

		if hasDollarEscape(svc) {
			if f.dollarEscaped == nil {
				f.dollarEscaped = map[string]bool{}
			}
			f.dollarEscaped[svcKey] = true
		}

		if len(svc.Command) > 0 {
			newCommand := make(Command, len(svc.Command))
			for i, entry := range svc.Command {
				location := fmt.Sprintf("command[%d]", i)
				entry, ierr := resolveArgv(f, FieldRef{Service: svcKey, Field: FieldCommand}, location, entry, interpolate)
				if ierr != nil {
					return nil, nil, ierr
				}
				resolved, entryUnresolved, perr := resolveCommandEntry(f, svcKey, location, entry, false, persist)
				if perr != nil {
					return nil, nil, perr
				}
				newCommand[i] = resolved
				unresolved = append(unresolved, entryUnresolved...)
			}
			svc.Command = newCommand
			changed = true
		}

		if len(svc.Entrypoint) > 0 {
			newEntry := make(Command, len(svc.Entrypoint))
			for i, entry := range svc.Entrypoint {
				location := fmt.Sprintf("entrypoint[%d]", i)
				entry, ierr := resolveArgv(f, FieldRef{Service: svcKey, Field: FieldEntrypoint}, location, entry, interpolate)
				if ierr != nil {
					return nil, nil, ierr
				}
				if !hasSavedSecret(entry) {
					newEntry[i] = unescapeDollar(entry)
					continue
				}
				resolved, entryUnresolved, perr := resolveCommandEntry(f, svcKey, location, entry, true, persist)
				if perr != nil {
					return nil, nil, perr
				}
				newEntry[i] = resolved
				unresolved = append(unresolved, entryUnresolved...)
			}
			svc.Entrypoint = newEntry
			changed = true
		}
		if svc.Healthcheck != nil && len(svc.Healthcheck.Test) > 0 {
			hc := *svc.Healthcheck
			hc.Test = unescapeEntries(hc.Test)
			svc.Healthcheck = &hc
			changed = true
		}

		for _, field := range []struct {
			key string
			val *string
		}{{FieldUser, &svc.User}, {FieldWorkingDir, &svc.WorkingDir}} {
			if *field.val == "" {
				continue
			}
			resolved, ferr := resolveScalarField(f, FieldRef{Service: svcKey, Field: field.key}, field.key, *field.val, interpolate)
			if ferr != nil {
				return nil, nil, ferr
			}
			*field.val = resolved
			changed = true
		}

		scalarsChanged, serr := resolveServiceScalars(f, svcKey, &svc, interpolate)
		if serr != nil {
			return nil, nil, serr
		}
		changed = changed || scalarsChanged

		fileUnresolved, ferr := resolveFileMagicVars(svcKey, &svc, generated, generate)
		if ferr != nil {
			return nil, nil, ferr
		}
		if len(svc.Files) > 0 {
			changed = true
		}
		unresolved = append(unresolved, fileUnresolved...)

		if interpolate {
			f.fillBareEnv(svcKey, &svc)
		}

		if len(svc.Environment) == 0 {
			if changed {
				f.Services[svcKey] = svc
			}
			continue
		}
		newEnv := make(Environment, len(svc.Environment))
		// Sorted so unresolved, warnings and persist order are deterministic.
		for _, envKey := range slices.Sorted(maps.Keys(svc.Environment)) {
			value := svc.Environment[envKey]
			// A single quoted env_file value is literal, as Compose reads it.
			if f.literalEnv[svcKey][envKey] {
				newEnv[envKey] = value
				continue
			}
			if interpolate {
				var ierr error
				value, ierr = f.fill(FieldRef{Service: svcKey, Field: FieldEnv, Key: envKey}, fmt.Sprintf("env %q", envKey), value)
				if ierr != nil {
					return nil, nil, ierr
				}
			}
			vars := FindMagicVars(value)
			if len(vars) == 0 {
				newEnv[envKey] = unescapeDollar(value)
				continue
			}

			if len(vars) == 1 && vars[0].Token == value {
				v := vars[0]
				if val, ok := resolveDomainVar(f, svcKey, v); ok {
					newEnv[envKey] = val
					continue
				}
				if v.Generatable {
					val, genErr := resolveGenerated(generated, v, generate)
					if genErr != nil {
						return nil, nil, fmt.Errorf("service %q: env %q: %w", svcKey, envKey, genErr)
					}
					if err := persist(svcKey, envKey, val); err != nil {
						return nil, nil, fmt.Errorf("service %q: env %q: persist secret: %w", svcKey, envKey, err)
					}
					secretEnv[svcKey] = append(secretEnv[svcKey], envKey)
					continue
				}
				if v.HasDefault {
					newEnv[envKey] = v.Default
					continue
				}
				unresolved = append(unresolved, UnresolvedVar{Service: svcKey, EnvKey: envKey, Token: v.Token})
				continue
			}

			resolved := value
			hasSecret := false
			for _, v := range vars {
				if val, ok := resolveDomainVar(f, svcKey, v); ok {
					resolved = strings.Replace(resolved, v.Token, val, 1)
					continue
				}
				if v.Generatable {
					val, genErr := resolveGenerated(generated, v, generate)
					if genErr != nil {
						return nil, nil, fmt.Errorf("service %q: env %q: %w", svcKey, envKey, genErr)
					}
					resolved = strings.Replace(resolved, v.Token, val, 1)
					hasSecret = true
					continue
				}
				if v.HasDefault {
					resolved = strings.Replace(resolved, v.Token, v.Default, 1)
					continue
				}
				unresolved = append(unresolved, UnresolvedVar{Service: svcKey, EnvKey: envKey, Token: v.Token})
			}
			resolved = unescapeDollar(resolved)
			if hasSecret {
				if err := persist(svcKey, envKey, resolved); err != nil {
					return nil, nil, fmt.Errorf("service %q: env %q: persist secret: %w", svcKey, envKey, err)
				}
				secretEnv[svcKey] = append(secretEnv[svcKey], envKey)
				continue
			}
			newEnv[envKey] = resolved
		}
		svc.Environment = newEnv
		f.Services[svcKey] = svc
	}
	return secretEnv, unresolved, nil
}

func (f *File) urlFor(host string) string {
	if f.PublicURL != nil {
		return f.PublicURL(host)
	}
	return "https://" + host
}

// resolveDomainVar resolves ${SERVICE_FQDN_*} to the referencing service's
// bare host and ${SERVICE_URL_*} to https://host. The token's own key
// suffix means "my own public address". A service without one that wrote a
// ":-default" gets the address of the service the suffix names, else the default.
func resolveDomainVar(f *File, svcKey string, v MagicVar) (string, bool) {
	if !v.IsDomain() {
		return "", false
	}
	domain := f.Domains[svcKey]
	if domain == "" {
		domain = f.RuntimeDomains[svcKey]
	}
	if domain == "" && v.HasDefault {
		if named := matchServiceKey(f, stripPortSuffix(v.Key)); named != "" {
			if domain = f.Domains[named]; domain == "" {
				domain = f.RuntimeDomains[named]
			}
		}
	}
	if domain == "" || strings.Contains(domain, "*") {
		return "", false
	}
	switch v.Kind {
	case "URL":
		return f.urlFor(domain), true
	case "SECURE", "INSECURE":
		return schemeFlag(v.Kind, f.urlFor(domain)), true
	}
	return domain, true
}

// resolveServiceScalars interpolates image, ports, labels, restart and scale in place.
func resolveServiceScalars(f *File, svcKey string, svc *Service, interpolate bool) (bool, error) {
	changed := false
	if interpolate {
		var err error
		if changed, err = resolvePorts(f, svcKey, svc); err != nil {
			return false, err
		}
	}
	if svc.Image != "" {
		image, err := resolveScalarField(f, FieldRef{Service: svcKey, Field: FieldImage}, FieldImage, svc.Image, interpolate)
		if err != nil {
			return false, err
		}
		if image == "" {
			return false, fmt.Errorf("service %q: image: is empty after variable substitution", svcKey)
		}
		svc.Image, changed = image, true
	}
	if len(svc.Labels) > 0 {
		labels := make(map[string]string, len(svc.Labels))
		for _, k := range slices.Sorted(maps.Keys(svc.Labels)) {
			v, err := resolveScalarField(f, FieldRef{Service: svcKey, Field: FieldLabels, Key: k}, "labels."+k, svc.Labels[k], interpolate)
			if err != nil {
				return false, err
			}
			labels[k] = v
		}
		svc.Labels, changed = labels, true
	}
	if svc.Restart != "" {
		restart, err := resolveScalarField(f, FieldRef{Service: svcKey, Field: FieldRestart}, FieldRestart, svc.Restart, interpolate)
		if err != nil {
			return false, err
		}
		svc.restartWritten, svc.Restart, changed = svc.Restart, restart, true
	}
	if svc.Scale != "" {
		scale, err := resolveScalarField(f, FieldRef{Service: svcKey, Field: FieldScale}, FieldScale, string(svc.Scale), interpolate)
		if err != nil {
			return false, err
		}
		svc.scaleWritten, svc.Scale, changed = string(svc.Scale), yamlScalarString(scale), true
	}
	return changed, nil
}

// resolveArgv interpolates one argv entry and leaves "$$" as the sentinel, so
// the magic-var pass never reads an escaped dollar as the start of a token.
func resolveArgv(f *File, ref FieldRef, location, entry string, interpolate bool) (string, error) {
	if !interpolate {
		return strings.ReplaceAll(strings.ReplaceAll(entry, "\x00", ""), "$$", dollarSentinel), nil
	}
	return f.fill(ref, location, entry)
}

// resolveCommandEntry resolves every magic var in one Command entry the
// same way an embedded Environment token resolves (FQDN and
// bash-default tokens substitute in place), except a generatable-kind
// token: Command has no secret-storage indirection to land a generated
// value in (see ResolveMagicVars), so it's reported as unresolved
// instead of generated.
func resolveCommandEntry(f *File, svcKey, location, entry string, promptedOnly bool, persist func(serviceKey, envKey, value string) error) (string, []UnresolvedVar, error) {
	// entry comes from resolveArgv, so "$$" is already a sentinel here.
	vars := FindMagicVars(entry)
	if len(vars) == 0 {
		return unescapeDollar(entry), nil, nil
	}

	resolved := entry
	var unresolved []UnresolvedVar
	for _, v := range vars {
		// A saved template's prompted secret keeps its placeholder in desired
		// state; the value is sealed per app and filled in at container create.
		if isSavedSecretVar(v) {
			val := f.PromptedValues[v.Key]
			switch {
			case val != "":
				if err := persist(svcKey, PromptedArgSecretKey(v.Key), val); err != nil {
					return "", nil, fmt.Errorf("service %q: %s: persist prompted value: %w", svcKey, location, err)
				}
			case f.PromptedSealed != nil && f.PromptedSealed(svcKey, v.Key):
			case v.HasDefault:
				resolved = strings.Replace(resolved, v.Token, v.Default, 1)
			default:
				unresolved = append(unresolved, UnresolvedVar{Service: svcKey, EnvKey: v.Key, Token: v.Token})
			}
			continue
		}
		if promptedOnly {
			continue
		}
		if val, ok := resolveDomainVar(f, svcKey, v); ok {
			resolved = strings.Replace(resolved, v.Token, val, 1)
			continue
		}
		if v.Generatable {
			unresolved = append(unresolved, UnresolvedVar{Service: svcKey, EnvKey: location, Token: v.Token})
			continue
		}
		if v.HasDefault {
			resolved = strings.Replace(resolved, v.Token, v.Default, 1)
			continue
		}
		unresolved = append(unresolved, UnresolvedVar{Service: svcKey, EnvKey: location, Token: v.Token})
	}
	return unescapeDollar(resolved), unresolved, nil
}

// savedSecretKeyRe is the key shape a saved template gives a prompted
// command argument, so a user's own ${SERVICE_SECRET_X} is left alone.
var savedSecretKeyRe = regexp.MustCompile(`^[A-Z0-9_]+_(COMMAND|ENTRYPOINT)_SECRET_[0-9]+$`)

func isSavedSecretVar(v MagicVar) bool {
	return v.Kind == secretPlaceholderKind && savedSecretKeyRe.MatchString(v.Key)
}

func hasSavedSecret(entry string) bool {
	for _, v := range FindMagicVars(entry) {
		if isSavedSecretVar(v) {
			return true
		}
	}
	return false
}

// unescapeEntries turns Compose's "$$" escape into a literal "$" in argv
// entries that never receive magic-var values, so secrets stay out of argv.
func unescapeEntries(in []string) []string {
	out := make([]string, len(in))
	for i, e := range in {
		out[i] = unescapeDollar(strings.ReplaceAll(strings.ReplaceAll(e, "\x00", ""), "$$", dollarSentinel))
	}
	return out
}

func resolveGenerated(cache map[string]string, v MagicVar, generate func(kind, key string, length int) (string, error)) (string, error) {
	cacheKey := v.Kind + ":" + v.Key
	if val, ok := cache[cacheKey]; ok {
		return val, nil
	}
	val, err := generate(v.Kind, v.Key, v.Length)
	if err != nil {
		return "", fmt.Errorf("generate %s: %w", v.Token, err)
	}
	cache[cacheKey] = val
	return val, nil
}

// resolveScalarField expands ${VAR} and ${VAR:-default} in a single-value key
// such as user:; an unset variable without a default is left for validation.
func resolveScalarField(f *File, ref FieldRef, location, value string, interpolate bool) (string, error) {
	svcKey := ref.Service
	if interpolate {
		v, err := f.fill(ref, location, value)
		if err != nil {
			return "", err
		}
		value = v
	}
	for _, v := range FindMagicVars(value) {
		if rv, ok := resolveDomainVar(f, svcKey, v); ok {
			value = strings.Replace(value, v.Token, rv, 1)
		} else if v.HasDefault && !v.Generatable {
			value = strings.Replace(value, v.Token, v.Default, 1)
		}
	}
	return unescapeDollar(value), nil
}

func hasDollarEscape(svc Service) bool {
	lists := [][]string{svc.Command, svc.Entrypoint}
	if svc.Healthcheck != nil {
		lists = append(lists, svc.Healthcheck.Test)
	}
	for _, l := range lists {
		for _, e := range l {
			if strings.Contains(e, "$$") {
				return true
			}
		}
	}
	return false
}
