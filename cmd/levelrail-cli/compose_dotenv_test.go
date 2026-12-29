package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestComposeDotEnvIsOfferedByName(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{".env": "DB_PASSWORD=fake-value\nUNRELATED=fake-extra\n"})
	refused := &apiclient.APIError{MissingVariables: []apiclient.MissingVariable{{Name: "DB_PASSWORD"}, {Name: "ABSENT"}}}
	for _, tc := range []struct {
		name, input, envFile string
		err                  error
		sent                 bool
	}{
		{name: "accepted", input: "y\n", err: refused, sent: true},
		{name: "declined by default", input: "\n", err: refused},
		{name: "env file given", input: "y\n", envFile: "other.env", err: refused},
		{name: "other failure", input: "y\n", err: errors.New("boom")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stderr := &bytes.Buffer{}
			f := composeFolder{dir: dir, envFile: tc.envFile}
			got := f.offerDotEnv("shop", tc.err, strings.NewReader(tc.input), stderr)
			if tc.sent != (len(got) == 1 && got["DB_PASSWORD"] == "fake-value") || (!tc.sent && got != nil) {
				t.Errorf("sent %d variable(s), want sent = %v", len(got), tc.sent)
			}
			if strings.Contains(stderr.String(), "fake-") {
				t.Errorf("prompt must never show values: %q", stderr.String())
			}
		})
	}
}
