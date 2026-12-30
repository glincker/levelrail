package localmode

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
)

func TestMissingCredentialHelpers(t *testing.T) {
	lookPath := func(name string) (string, error) {
		if name == "docker-credential-present" {
			return "/bin/x", nil
		}
		return "", errors.New("not found")
	}
	for _, tc := range []struct {
		name, config string
		want         int
		wantErr      bool
	}{
		{"present", `{"credsStore":"present"}`, 0, false},
		{"missing store and registry", `{"credsStore":"desktop","credHelpers":{"ghcr.io":"gone"},"auths":{"x":{"auth":"SECRET"}}}`, 2, false},
		{"no config", "", 0, false},
		{"damaged", `{"auths":{"x":{"auth":"SECRET"`, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			read := func(string) ([]byte, error) {
				if tc.config == "" {
					return nil, fs.ErrNotExist
				}
				return []byte(tc.config), nil
			}
			got, err := MissingCredentialHelpers(lookupFrom(map[string]string{"HOME": "/h"}), read, lookPath)
			if len(got) != tc.want || (err != nil) != tc.wantErr {
				t.Fatalf("got %v, %v", got, err)
			}
			out := strings.Join(got, " ")
			if err != nil {
				out += err.Error()
			}
			if strings.Contains(out, "SECRET") {
				t.Fatalf("secret in output: %s", out)
			}
		})
	}
}

func lookupFrom(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}
