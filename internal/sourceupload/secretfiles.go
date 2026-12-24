package sourceupload

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/go-git/go-git/v5/plumbing/format/gitignore"
)

// secretFilePatterns are names that hold credentials by convention, in lower case. They are wider
// than the secret entries of DefaultIgnores because the caller offers no way to send one anyway.
var secretFilePatterns = []string{
	".env", ".env.*", "*.env", ".envrc",
	"*.pem", "*.key", "*.p12", "*.pfx", "*.jks", "*.keystore", "*.ppk", "*.kdbx",
	"id_rsa*", "id_dsa*", "id_ecdsa*", "id_ed25519*",
	".npmrc", ".netrc", ".pgpass", ".pypirc", ".git-credentials", "credentials.json",
	"*.tfstate", "*.tfstate.*", "*.tfvars",
	".ssh", ".aws", ".gnupg", ".kube",
}

var secretFileMatcher = func() gitignore.Matcher {
	ps := make([]gitignore.Pattern, 0, len(secretFilePatterns))
	for _, p := range secretFilePatterns {
		ps = append(ps, gitignore.ParsePattern(p, nil))
	}
	return gitignore.NewMatcher(ps)
}()

// LooksSecret reports whether rel, a slash separated file path, names an env or key file. Case is ignored.
func LooksSecret(rel string) bool {
	// ref: 86d5a7f5e4ab
	parts := strings.Split(strings.ToLower(rel), "/")
	if slices.Contains(envTemplates, parts[len(parts)-1]) {
		return false
	}
	return secretFileMatcher.Match(parts, false)
}

// SecretFiles lists the env and key files under root, for a receiver that must
// not rely on the sender having left them out.
func SecretFiles(root string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		if rel = filepath.ToSlash(rel); LooksSecret(rel) {
			out = append(out, rel)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("sourceupload: list secret files: %w", err)
	}
	return out, nil
}
