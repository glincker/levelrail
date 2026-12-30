package localmode

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
)

// MissingCredentialHelpers names each sign-in helper the Docker config asks for that is not on
// PATH. Only credsStore and credHelpers are read, so no stored secret can reach the output.
func MissingCredentialHelpers(lookupEnv func(string) (string, bool), readFile func(string) ([]byte, error), lookPath func(string) (string, error)) ([]string, error) {
	// ref: 27825e20e36d
	get := func(k string) string { v, _ := lookupEnv(k); return strings.TrimSpace(v) }
	dir := get("DOCKER_CONFIG")
	if dir == "" {
		home := get("HOME")
		if home == "" {
			return nil, nil
		}
		dir = filepath.Join(home, ".docker")
	}
	path := filepath.Join(dir, "config.json")
	raw, err := readFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var cfg struct {
		CredsStore  string            `json:"credsStore"`
		CredHelpers map[string]string `json:"credHelpers"`
	}
	// The decode error is dropped: it can quote the file's content.
	if json.Unmarshal(raw, &cfg) != nil {
		return nil, fmt.Errorf("%s is not valid JSON", path)
	}
	var out []string
	missing := func(helper string) bool {
		if helper == "" {
			return false
		}
		_, err := lookPath("docker-credential-" + helper)
		return err != nil
	}
	if missing(cfg.CredsStore) {
		out = append(out, fmt.Sprintf("%s: \"credsStore\" names %q, but docker-credential-%s is not installed. Remove that line or install the helper.",
			path, cfg.CredsStore, cfg.CredsStore))
	}
	registries := make([]string, 0, len(cfg.CredHelpers))
	for r := range cfg.CredHelpers {
		registries = append(registries, r)
	}
	slices.Sort(registries)
	for _, r := range registries {
		if h := cfg.CredHelpers[r]; missing(h) {
			out = append(out, fmt.Sprintf("%s: \"credHelpers\" for %q names %q, but docker-credential-%s is not installed. Remove that entry or install the helper.",
				path, r, h, h))
		}
	}
	return out, nil
}
