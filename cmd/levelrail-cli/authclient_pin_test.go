package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestLoginAgainstWrongFingerprintSendsNothing(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer srv.Close()
	t.Setenv(apiclient.EnvTLSFingerprint, strings.Repeat("0", 64))
	c, err := newAuthSessionClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Login(context.Background(), "u", "p"); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Fatalf("login err = %v, want a certificate refusal", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("server got %d requests", hits.Load())
	}
}
