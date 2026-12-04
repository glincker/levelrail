package application

import (
	"context"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestResolveDatabaseURLMongoFamilyAuthenticatesAgainstAdmin(t *testing.T) {
	c := &Controller{secretResolver: staticSecret("pw")}
	for engine, want := range map[string][]string{
		store.EngineMongoDB:    {"mongodb://main:pw@db:27017/main?authSource=admin"},
		store.EngineDocumentDB: {"mongodb://main:pw@db:27017/main?", "authSource=admin", "tls=true", "tlsAllowInvalidCertificates=true"},
	} {
		got, err := c.resolveDatabaseURL(context.Background(), "main", engine, "db", 27017, false)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("%s url = %q, want %q", engine, got, w)
			}
		}
	}
}

type staticSecret string

func (s staticSecret) Resolve(context.Context, string, string) (string, error) { return string(s), nil }

func (s staticSecret) Exists(context.Context, string, string) (bool, error) { return true, nil }
