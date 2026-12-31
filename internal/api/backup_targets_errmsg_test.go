package api

import (
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	smithyhttp "github.com/aws/smithy-go/transport/http"
)

func TestBackupTargetTestErrorMessage(t *testing.T) {
	cases := []struct {
		name   string
		status int
		want   string
	}{
		{"forbidden names the IAM actions", http.StatusForbidden, "s3:ListBucket"},
		{"wrong region", http.StatusMovedPermanently, "another region"},
		{"bad request is a region hint", http.StatusBadRequest, "check the region"},
		{"missing bucket", http.StatusNotFound, "bucket not found"},
		{"other status falls through", http.StatusInternalServerError, "could not reach backup target"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := &smithyhttp.ResponseError{
				Response: &smithyhttp.Response{Response: &http.Response{StatusCode: tc.status}},
				Err:      errors.New("boom"),
			}
			if got := backupTargetTestErrorMessage(err); !strings.Contains(got, tc.want) {
				t.Fatalf("message = %q, want it to contain %q", got, tc.want)
			}
		})
	}
}

func TestBackupTargetTestErrorMessageLocalFolder(t *testing.T) {
	err := fmt.Errorf("put object: %w", &fs.PathError{Op: "mkdir", Path: "/x/secret-dir", Err: errors.New("not a directory")})
	got := backupTargetTestErrorMessage(err)
	if !strings.Contains(got, "local backup folder") || !strings.Contains(got, "not a directory") || strings.Contains(got, "secret-dir") {
		t.Fatalf("message = %q, want a local folder hint without the path", got)
	}
}

func TestWriteBackupTargetTestErrorLocalFolderCode(t *testing.T) {
	rec := httptest.NewRecorder()
	writeBackupTargetTestError(rec, &fs.PathError{Op: "mkdir", Path: "/x", Err: errors.New("not a directory")})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), errCodeBackupFolderUnusable) {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}
