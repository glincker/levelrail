package backup

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
	"os"
	"testing"
	"time"
)

// Runs against Azurite or a real account. Set LEVELRAIL_LIVE_AZURE_ENDPOINT (the Blob service
// URL), _ACCOUNT, _KEY and _CONTAINER; the container is created when missing.
func TestAzureBlob_Live_RoundTrip(t *testing.T) {
	endpoint, account := os.Getenv("LEVELRAIL_LIVE_AZURE_ENDPOINT"), os.Getenv("LEVELRAIL_LIVE_AZURE_ACCOUNT")
	key, container := os.Getenv("LEVELRAIL_LIVE_AZURE_KEY"), os.Getenv("LEVELRAIL_LIVE_AZURE_CONTAINER")
	if endpoint == "" || account == "" || key == "" || container == "" {
		t.Skip("LEVELRAIL_LIVE_AZURE_ENDPOINT, _ACCOUNT, _KEY and _CONTAINER not all set")
	}
	set := defaultAzureSettings()
	set.AllowPrivate, set.BlockSize = true, 64<<10
	SetAzureSource(func() AzureSettings { return set })
	t.Cleanup(func() { SetAzureSource(defaultAzureSettings) })

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	dest := Destination{Endpoint: AzureEndpointScheme + endpoint, Bucket: container, AccessKeyID: account, SecretAccessKey: key}
	a, err := newAzureBlob(dest)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := a.do(ctx, azureRequest{method: http.MethodPut, query: url.Values{"restype": {"container"}}})
	if err != nil {
		t.Fatalf("create container: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusConflict {
		t.Fatalf("create container: %v", azureStatusErr("create container", resp))
	}

	body := bytes.Repeat([]byte("levelrail azure "), 20000)
	name := "live test/dump +1.sql"
	if err := a.Upload(ctx, name, bytes.NewReader(body)); err != nil {
		t.Fatalf("upload: %v", err)
	}
	if err := a.Upload(ctx, "live test/empty", bytes.NewReader(nil)); err != nil {
		t.Fatalf("upload empty: %v", err)
	}
	for _, offset := range []int64{0, 100000} {
		rc, err := a.Download(ctx, name, offset)
		if err != nil {
			t.Fatalf("download at %d: %v", offset, err)
		}
		got, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil || !bytes.Equal(got, body[offset:]) {
			t.Fatalf("download at %d: %d bytes, %v", offset, len(got), err)
		}
	}
	objs, err := a.List(ctx, "live test/")
	if err != nil || len(objs) != 2 {
		t.Fatalf("list = %v, %v", objs, err)
	}
	for _, o := range objs {
		if err := a.Delete(ctx, o.Key); err != nil {
			t.Fatalf("delete %s: %v", o.Key, err)
		}
	}
	if err := a.Delete(ctx, name); err != nil {
		t.Fatalf("delete again: %v", err)
	}
	if _, err := a.Probe(ctx); err != nil {
		t.Fatalf("probe: %v", err)
	}
}
