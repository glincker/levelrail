package diagnose

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// Cause codes of a first boot that fails on its own setup.
const (
	CauseAppKeyMissing      = "APP_KEY_MISSING"
	CauseCSRFOriginRefused  = "CSRF_ORIGIN_REFUSED"
	CauseReadOnlyFilesystem = "READ_ONLY_FILESYSTEM"
	CauseUntrustedCert      = "UNTRUSTED_CERTIFICATE"
)

// The server never generates these keys: a value in a diagnosis would be stored and shown.
var appKeyRes = []struct {
	re       *regexp.Regexp
	env      string
	generate string
}{
	{regexp.MustCompile(`No application encryption key has been specified|MissingAppKeyException`), "APP_KEY", "laravel"},
	{regexp.MustCompile("Missing `secret_key_base` for"), "SECRET_KEY_BASE", "hex"},
	{regexp.MustCompile(`The SECRET_KEY setting must not be empty`), "SECRET_KEY", "base64"},
}

// env is empty where the fix is a code or framework setting, so those stay manual.
var csrfOriginRes = []struct {
	re   *regexp.Regexp
	env  string
	hint string
}{
	{regexp.MustCompile(`Origin checking failed - \S+ does not match any trusted origins`), "CSRF_TRUSTED_ORIGINS", "Set CSRF_TRUSTED_ORIGINS (or the setting your app reads into it) to the app's own https address."},
	{regexp.MustCompile(`HTTP Origin header \([^)]*\) didn't match request\.base_url`), "", "Make sure the app sees HTTPS behind the proxy (config.assume_ssl = true) and that its own https address is the configured host."},
	{regexp.MustCompile(`Cross-site (?:POST|PUT|PATCH|DELETE) form submissions are forbidden`), "ORIGIN", "Set ORIGIN to the app's own https address."},
	{regexp.MustCompile(`x-forwarded-host.{0,120}does not match .{0,20}origin.{0,20}header`), "", "Add the app's own domain to serverActions.allowedOrigins."},
}

var readOnlyRes = []*regexp.Regexp{
	regexp.MustCompile(`EROFS: read-only file system, \w+ '([^']+)'`),
	regexp.MustCompile(`Read-only file system: '([^']+)'`),
	regexp.MustCompile(`open (/[^\s:]+): read-only file system`),
	regexp.MustCompile(`cannot (?:create|touch|open|write)[^:']*'([^']+)': Read-only file system`),
	regexp.MustCompile(`(/[^\s:'"]+): Read-only file system`),
}

var untrustedCertRe = regexp.MustCompile(`x509: certificate signed by unknown authority|SELF_SIGNED_CERT_IN_CHAIN|DEPTH_ZERO_SELF_SIGNED_CERT|UNABLE_TO_VERIFY_LEAF_SIGNATURE|CERTIFICATE_VERIFY_FAILED|unable to get local issuer certificate`)

func ruleAppKeyMissing(in Input, lines []line) *Cause {
	// ref: 55b426d52a47
	for _, k := range appKeyRes {
		l, _, ok := firstMatch(lines, k.re)
		if !ok {
			continue
		}
		return &Cause{
			Code:        CauseAppKeyMissing,
			Title:       "Application secret key is not set",
			Explanation: "The app cannot start without " + k.env + ", the key it signs and encrypts with.",
			Confidence:  ConfidenceHigh,
			Evidence:    []Signal{evidence(l)},
			Fixes: []Fix{{
				Label:    "Generate " + k.env + " and add it as a secret",
				Kind:     FixManual,
				Changes:  []Change{{Field: "env." + k.env, NeedsInput: true}},
				Hint:     "Run: apps secrets set " + appArg(in) + " " + k.env + " --generate " + k.generate + " --apply . The CLI generates it, stores it as a secret and never prints it. Keep it: changing it later invalidates sessions and encrypted data.",
				Redeploy: true,
			}},
		}
	}
	return nil
}

func ruleCSRFOrigin(in Input, lines []line) *Cause {
	if in.Facts.BuildFailed {
		return nil
	}
	for _, c := range csrfOriginRes {
		l, _, ok := firstMatch(lines, c.re)
		if !ok {
			continue
		}
		// The origin in the log is chosen by the caller, so it is never proposed as a value.
		fix := Fix{Label: "Tell the app its public origin", Kind: FixManual, Hint: c.hint + " Do not trust an origin you do not recognize.", Redeploy: true}
		if c.env != "" {
			fix.Changes = []Change{{Field: "env." + c.env, NeedsInput: true}}
		}
		return &Cause{
			Code:        CauseCSRFOriginRefused,
			Title:       "Request origin refused by CSRF protection",
			Explanation: "The app refused a form or API request because the browser's origin is not one it trusts. Behind a proxy this usually means the app does not know its public address.",
			Confidence:  ConfidenceHigh,
			Evidence:    []Signal{evidence(l)},
			Fixes:       []Fix{fix},
		}
	}
	return nil
}

// applyVerifiedOrigin turns the CSRF advice into a patch when the app has a
// verified domain of its own and the variable is not set yet.
func applyVerifiedOrigin(causes []Cause, in Input) (string, string) {
	origin := in.Facts.VerifiedOrigin
	if origin == "" || in.Facts.BuildFailed {
		return "", ""
	}
	for i, c := range causes {
		if c.Code != CauseCSRFOriginRefused || len(c.Fixes) == 0 || len(c.Fixes[0].Changes) != 1 {
			continue
		}
		fix := c.Fixes[0]
		key, ok := strings.CutPrefix(fix.Changes[0].Field, "env.")
		if !ok || fix.Kind != FixManual || slices.Contains(in.Facts.EnvKeys, key) || slices.Contains(in.Facts.SharedEnvKeys, key) {
			continue
		}
		old := fix.Label
		fix.Label = "Set " + key + " to " + origin
		fix.Kind = FixPatch
		fix.Changes = []Change{{Field: "env." + key, To: origin}}
		fix.Hint = "Sets " + key + " to " + origin + ", this app's own verified domain. Confirm it is the address your users open. Do not trust an origin you do not recognize."
		causes[i].Fixes = append([]Fix{fix}, c.Fixes[1:]...)
		return old, fix.Label
	}
	return "", ""
}

var (
	commandPathRe    = regexp.MustCompile(`^/[A-Za-z0-9._/-]+$`)
	volumeNameJunkRe = regexp.MustCompile(`[^a-z0-9]+`)
)

// volumeNameFor derives a volume name from a directory's last segment.
func volumeNameFor(dir string) string {
	name := strings.Trim(volumeNameJunkRe.ReplaceAllString(strings.ToLower(path.Base(dir)), "-"), "-")
	if name == "" {
		return "data"
	}
	if name[0] < 'a' || name[0] > 'z' {
		return "data-" + name
	}
	return name
}

// appArg is the app name in a suggested command.
func appArg(in Input) string {
	if in.ServiceName == "" {
		return "<app>"
	}
	return in.ServiceName
}

func ruleReadOnlyFilesystem(in Input, lines []line) *Cause {
	l, m, ok := firstMatchAny(lines, readOnlyRes)
	if !ok {
		return nil
	}
	target := "a path"
	fix := Fix{Label: "Mount a volume where the app writes", Kind: FixManual, Hint: "Add a volume for the directory the app writes to.", Redeploy: true}
	if namedPath(m[1]) {
		target = m[1]
		if dir := path.Dir(target); dir != "/" {
			fix.Label = "Add a volume at " + dir
			fix.Changes = []Change{{Field: "volume.mount", To: dir}}
			// The path comes from a log, so only a plain one goes into a command.
			if commandPathRe.MatchString(dir) {
				fix.Hint = "Run: apps volumes attach " + appArg(in) + " --name " + volumeNameFor(dir) + " --path " + dir + " ."
			}
		}
	}
	fix.Hint += " If the app needs to write across its own image, turn off the read-only root filesystem option."
	return &Cause{
		Code:        CauseReadOnlyFilesystem,
		Title:       "Write to a read-only filesystem",
		Explanation: "The app tried to write to " + target + ", which is read-only.",
		Confidence:  ConfidenceHigh,
		Evidence:    []Signal{evidence(l)},
		Fixes:       []Fix{fix},
	}
}

func ruleUntrustedCert(_ Input, lines []line) *Cause {
	l, _, ok := firstMatch(logLines(lines), untrustedCertRe)
	if !ok {
		return nil
	}
	return &Cause{
		Code:        CauseUntrustedCert,
		Title:       "TLS certificate is not trusted",
		Explanation: "A TLS connection failed because the certificate is signed by an authority this container does not trust, such as a private or self-signed CA.",
		Confidence:  ConfidenceHigh,
		Evidence:    []Signal{evidence(l)},
		Fixes:       []Fix{{Label: "Add the CA certificate", Kind: FixManual, Hint: "Mount the CA's certificate as a file and point the runtime at it (NODE_EXTRA_CA_CERTS for Node, SSL_CERT_FILE for most others). Keep certificate verification on.", Redeploy: true}},
	}
}
