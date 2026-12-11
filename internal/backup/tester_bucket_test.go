package backup

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestS3Tester_Test_BucketCheck(t *testing.T) {
	const listXML = `<?xml version="1.0" encoding="UTF-8"?><ListBucketResult><Name>levelrail-backups</Name><KeyCount>0</KeyCount></ListBucketResult>`
	const noBucket = `<?xml version="1.0" encoding="UTF-8"?><Error><Code>NoSuchBucket</Code></Error>`
	const denied = `<?xml version="1.0" encoding="UTF-8"?><Error><Code>AccessDenied</Code></Error>`
	tests := []struct {
		name       string
		headStatus int
		listStatus int
		listBody   string
		wantStatus int // 0 with wantErr nil means success
		wantErr    error
	}{
		{name: "healthy", headStatus: 200, listStatus: 200, listBody: listXML},
		{name: "list denied is tolerated", headStatus: 200, listStatus: 403, listBody: denied},
		{name: "head lies about a missing bucket", headStatus: 200, listStatus: 404, listBody: noBucket, wantStatus: 404},
		{name: "web page instead of S3", headStatus: 200, listStatus: 200, listBody: "<html><body>console</body></html>", wantErr: ErrNotS3Endpoint},
		{name: "empty 200", headStatus: 200, listStatus: 200, wantErr: ErrNotS3Endpoint},
		{name: "missing bucket", headStatus: 404, wantStatus: 404},
		{name: "bad credentials", headStatus: 403, wantStatus: 403},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodHead {
					w.WriteHeader(tt.headStatus)
					return
				}
				w.WriteHeader(tt.listStatus)
				_, _ = w.Write([]byte(tt.listBody))
			}))
			defer srv.Close()

			err := S3Tester{}.Test(context.Background(), testDestination(srv))
			var status interface{ HTTPStatusCode() int }
			switch {
			case tt.wantErr != nil:
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("Test() error = %v, want %v", err, tt.wantErr)
				}
			case tt.wantStatus != 0:
				if !errors.As(err, &status) || status.HTTPStatusCode() != tt.wantStatus {
					t.Fatalf("Test() error = %v, want HTTP %d", err, tt.wantStatus)
				}
			case err != nil:
				t.Fatalf("Test() error = %v", err)
			}
		})
	}
}
