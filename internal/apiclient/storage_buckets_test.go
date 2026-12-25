package apiclient

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestUploadBucketObjectDryRunSendsNothing(t *testing.T) {
	sent := 0
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { sent++ }))
	defer srv.Close()

	_, err := NewClient(srv.URL, "x", WithDryRun()).UploadBucketObject(context.Background(), "b1", "a", []byte("data"))
	var dry *DryRunError
	if !errors.As(err, &dry) || dry.Method != http.MethodPut || sent != 0 {
		t.Fatalf("err %v sent %d", err, sent)
	}
}
