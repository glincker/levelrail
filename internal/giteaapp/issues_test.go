package giteaapp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRepoIsPrivate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"private":true}`))
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client()}
	private, err := c.RepoIsPrivate(context.Background(), srv.URL, "t", "o/r")
	if err != nil || !private {
		t.Fatalf("private = %v, err = %v", private, err)
	}
}
