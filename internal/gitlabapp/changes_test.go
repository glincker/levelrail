package gitlabapp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestChangedFilesOverflow(t *testing.T) {
	body := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client()}
	ctx := context.Background()
	many := strings.TrimSuffix(strings.Repeat(`{"new_path":"a"},`, diffFilesCap), ",")
	for _, body = range []string{`{"compare_timeout":true,"diffs":[]}`, `{"diffs":[` + many + `]}`} {
		if _, err := c.CompareChangedFiles(ctx, srv.URL, "tok", "g/p", "a", "b"); !errors.Is(err, ErrChangedFilesTruncated) {
			t.Fatalf("compare err = %v, want ErrChangedFilesTruncated", err)
		}
	}
	for _, body = range []string{`{"overflow":true,"changes":[]}`, `{"changes_count":"1000+","changes":[]}`} {
		if _, err := c.MergeRequestChangedFiles(ctx, srv.URL, "tok", "g/p", 1); !errors.Is(err, ErrChangedFilesTruncated) {
			t.Fatalf("merge request err = %v, want ErrChangedFilesTruncated", err)
		}
	}
	body = `{"diffs":[{"new_path":"a"}]}`
	if got, err := c.CompareChangedFiles(ctx, srv.URL, "tok", "g/p", "a", "b"); err != nil || len(got) != 1 {
		t.Fatalf("got %v, err %v", got, err)
	}
}
