package githubapp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCreateIssuePermissionDenied(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client()}
	_, err := c.CreateIssue(context.Background(), srv.URL, "t", "o", "r", "title", "body")
	if !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("err = %v", err)
	}
}

func TestRepoIsPrivate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"private":true}`))
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client()}
	private, err := c.RepoIsPrivate(context.Background(), srv.URL, "t", "o", "r")
	if err != nil || !private {
		t.Fatalf("private = %v, err = %v", private, err)
	}
}
