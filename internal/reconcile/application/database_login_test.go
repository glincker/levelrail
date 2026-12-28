package application

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type loginSecrets map[string]string

func (l loginSecrets) Exists(_ context.Context, ns, key string) (bool, error) {
	_, ok := l[ns+"/"+key]
	return ok, nil
}

func (l loginSecrets) Resolve(_ context.Context, ns, key string) (string, error) {
	v, ok := l[ns+"/"+key]
	if !ok {
		return "", errors.New("missing")
	}
	return v, nil
}

func TestAsLinkLogin(t *testing.T) {
	c := &Controller{secretResolver: loginSecrets{"db/" + store.LinkRolePasswordKey("app_web"): "p@ss"}}
	ref := store.DatabaseEnvRef{Database: "db", Field: "url", Login: "app_web"}
	got, err := c.asLinkLogin(context.Background(), ref, "postgres://db:owner@db:5432/db?sslmode=prefer")
	if err != nil || got != "postgres://app_web:p%40ss@db:5432/db?sslmode=prefer" { //nolint:gosec // made-up login
		t.Fatalf("got %q, err %v", got, err)
	}
	ref.Login = "gone"
	if _, err := c.asLinkLogin(context.Background(), ref, got); err == nil {
		t.Fatal("a login without a password must fail, never fall back to the owner")
	}
}
