package objectstore

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/kit/netguard"
)

func TestListUnfinishedStopsOnStuckMarker(t *testing.T) {
	t.Setenv(netguard.AllowPrivateEnv, "true")
	lists := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("uploadId") {
			_, _ = w.Write([]byte("<ListPartsResult><IsTruncated>true</IsTruncated><NextPartNumberMarker>1</NextPartNumberMarker></ListPartsResult>"))
			return
		}
		lists++
		_, _ = w.Write([]byte("<ListMultipartUploadsResult><IsTruncated>true</IsTruncated><NextKeyMarker>p/a</NextKeyMarker><NextUploadIdMarker>u</NextUploadIdMarker>" +
			"<Upload><Key>p/a</Key><UploadId>u</UploadId></Upload></ListMultipartUploadsResult>"))
	}))
	t.Cleanup(srv.Close)
	c, err := New(Config{Endpoint: srv.URL, Region: "auto", Bucket: "b", AccessKeyID: "k", SecretAccessKey: "s", PathStyle: true, MaxAttempts: 1})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	got, truncated, err := c.ListUnfinished(context.Background(), "p/", 100)
	if err != nil || !truncated || lists != 2 || len(got) != 2 {
		t.Fatalf("ListUnfinished = %d uploads, truncated %v, %d list calls, %v", len(got), truncated, lists, err)
	}
	if got[0].PartsKnown {
		t.Error("a part listing that does not advance must leave the activity unknown")
	}
}
