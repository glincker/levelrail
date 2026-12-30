package limadist

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInstallNamesAWebPage(t *testing.T) {
	for name, page := range map[string]string{
		"sign-in page": "\n<!DOCTYPE html><html>sign in</html>",
		"cut short":    "<html",
	} {
		t.Run(name, func(t *testing.T) {
			_, o := setup(t, release(t))
			h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/gzip")
				_, _ = w.Write([]byte(page))
			}))
			t.Cleanup(h.Close)
			o.BaseURL = h.URL
			_, err := Install(context.Background(), o)
			if !errors.Is(err, ErrWebPage) || !strings.Contains(err.Error(), "answered with a web page") {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestInstallIgnoresAWrongTypeHeader(t *testing.T) {
	s, o := setup(t, release(t))
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		s.ServeHTTP(w, r)
	}))
	t.Cleanup(h.Close)
	o.BaseURL = h.URL
	if _, err := Install(context.Background(), o); err != nil {
		t.Fatal(err)
	}
}

func TestDownloadErrorHidesTheMirrorPassword(t *testing.T) {
	_, o := setup(t, release(t))
	h := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(h.Close)
	o.BaseURL = strings.Replace(h.URL, "http://", "http://user:s3cretpw@", 1)
	_, err := Install(context.Background(), o)
	if err == nil || strings.Contains(err.Error(), "s3cretpw") {
		t.Fatalf("err = %v", err)
	}
}
