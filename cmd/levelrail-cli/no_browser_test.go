package main

import (
	"context"
	"errors"
	"os"
	"testing"
)

// No test may open a real browser: the approval page tests use a fake server that is gone
// by the time the tab loads, which shows up as a blank window.
func init() {
	_ = os.Setenv(envNoBrowser, "1")
}

func TestOpenBrowser_DisabledByEnv(t *testing.T) {
	t.Setenv(envNoBrowser, "1")
	if err := openBrowser(context.Background(), "http://127.0.0.1:1/x"); !errors.Is(err, errBrowserDisabled) {
		t.Fatalf("openBrowser must refuse when %s is set, got %v", envNoBrowser, err)
	}
}
