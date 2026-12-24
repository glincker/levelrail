package backup

import (
	"context"
	"crypto/md5" //nolint:gosec // mirrors the service's Content-MD5
	"encoding/base64"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"github.com/glincker/levelrail/kit/netguard"
)

// fakeBlob is the slice of the Blob service the client uses, one container, path style.
type fakeBlob struct {
	mu     sync.Mutex
	blocks map[string][]byte
	blobs  map[string][]byte
	sums   map[string]string
	puts   int
	// corrupt drops the last byte on commit, to prove the read back catches it.
	corrupt bool
}

func (f *fakeBlob) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !strings.HasPrefix(r.Header.Get("Authorization"), "SharedKey acct:") {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	name := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/acct/backups"), "/")
	q := r.URL.Query()
	body, _ := io.ReadAll(r.Body)
	switch {
	case r.Method == http.MethodPut && q.Get("comp") == "block":
		sum := md5.Sum(body) //nolint:gosec // see import
		if r.Header.Get("Content-MD5") != base64.StdEncoding.EncodeToString(sum[:]) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.puts++
		f.blocks[q.Get("blockid")] = body
		w.WriteHeader(http.StatusCreated)
	case r.Method == http.MethodPut && q.Get("comp") == "blocklist":
		var list struct {
			Latest []string `xml:"Latest"`
		}
		_ = xml.Unmarshal(body, &list)
		data := []byte{}
		for _, id := range list.Latest {
			data = append(data, f.blocks[id]...)
		}
		if f.corrupt && len(data) > 0 {
			data = data[:len(data)-1]
		}
		f.blobs[name], f.sums[name] = data, r.Header.Get("x-ms-blob-content-md5")
		w.WriteHeader(http.StatusCreated)
	case q.Get("comp") == "list":
		var names []string
		for n := range f.blobs {
			if strings.HasPrefix(n, q.Get("prefix")) {
				names = append(names, n)
			}
		}
		sort.Strings(names)
		// One blob per page, so pagination is exercised.
		start, _ := strconv.Atoi(q.Get("marker"))
		_, _ = io.WriteString(w, "<EnumerationResults><Blobs>")
		if start < len(names) {
			_, _ = io.WriteString(w, "<Blob><Name>"+names[start]+"</Name><Properties><Content-Length>"+
				strconv.Itoa(len(f.blobs[names[start]]))+"</Content-Length></Properties></Blob>")
		}
		next := ""
		if start+1 < len(names) {
			next = strconv.Itoa(start + 1)
		}
		_, _ = io.WriteString(w, "</Blobs><NextMarker>"+next+"</NextMarker></EnumerationResults>")
	default:
		data, ok := f.blobs[name]
		if !ok {
			w.Header().Set("x-ms-error-code", "BlobNotFound")
			w.WriteHeader(http.StatusNotFound)
			return
		}
		switch r.Method {
		case http.MethodDelete:
			delete(f.blobs, name)
			w.WriteHeader(http.StatusAccepted)
		case http.MethodHead:
			w.Header().Set("Content-MD5", f.sums[name])
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		default:
			if rng := r.Header.Get("x-ms-range"); rng != "" {
				from, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rng, "bytes="), "-"))
				w.WriteHeader(http.StatusPartialContent)
				data = data[from:]
			}
			_, _ = w.Write(data)
		}
	}
}

func azureFixture(t *testing.T, allowPrivate bool) (*fakeBlob, Destination) {
	t.Helper()
	f := &fakeBlob{blocks: map[string][]byte{}, blobs: map[string][]byte{}, sums: map[string]string{}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	set := defaultAzureSettings()
	set.AllowPrivate, set.BlockSize = allowPrivate, 4
	SetAzureSource(func() AzureSettings { return set })
	t.Cleanup(func() { SetAzureSource(defaultAzureSettings) })
	return f, Destination{Endpoint: AzureEndpointScheme + srv.URL + "/acct", Bucket: "backups", AccessKeyID: "acct",
		SecretAccessKey: base64.StdEncoding.EncodeToString([]byte("fixture"))}
}

func TestAzureBlobRoundTrip(t *testing.T) {
	f, dest := azureFixture(t, true)
	ctx, r := context.Background(), Routed{}
	for _, key := range []string{"db/one.sql", "db/two.sql"} {
		if err := r.Upload(ctx, dest, key, strings.NewReader("0123456789"), -1); err != nil {
			t.Fatalf("upload %s: %v", key, err)
		}
	}
	if f.puts != 6 {
		t.Errorf("blocks = %d, want 6", f.puts)
	}
	objs, err := r.List(ctx, dest, "db/")
	if err != nil || len(objs) != 2 || objs[0].Size != 10 {
		t.Fatalf("list = %v, %v", objs, err)
	}
	a, err := newAzureBlob(dest)
	if err != nil {
		t.Fatal(err)
	}
	rc, err := a.Download(ctx, "db/one.sql", 7)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(got) != "789" {
		t.Errorf("ranged read = %q", got)
	}
	for range 2 {
		if err := r.Delete(ctx, dest, "db/one.sql"); err != nil {
			t.Fatalf("delete: %v", err)
		}
	}
	if err := r.Test(ctx, dest); err != nil {
		t.Fatalf("test: %v", err)
	}
	if len(f.blobs) != 1 {
		t.Errorf("blobs left = %d, want 1", len(f.blobs))
	}
}

func TestAzureBlobRefusals(t *testing.T) {
	ctx, r := context.Background(), Routed{}

	f, dest := azureFixture(t, true)
	broken := io.MultiReader(strings.NewReader("0123456789"), iotest.ErrReader(io.ErrUnexpectedEOF))
	if err := r.Upload(ctx, dest, "cut.sql", broken, -1); !errors.Is(err, io.ErrUnexpectedEOF) || len(f.blobs) != 0 {
		t.Errorf("truncated stream: err %v, committed %d", err, len(f.blobs))
	}
	f.corrupt = true
	if err := r.Upload(ctx, dest, "bad.sql", strings.NewReader("0123456789"), -1); err == nil || len(f.blobs) != 0 {
		t.Errorf("short object: err %v, left %d", err, len(f.blobs))
	}
	bad := dest
	bad.SecretAccessKey = "not base64 !!"
	if err := r.Test(ctx, bad); !errors.Is(err, ErrAzureBadKey) || strings.Contains(err.Error(), bad.SecretAccessKey) {
		t.Errorf("bad key: %v", err)
	}
	if err := (S3Uploader{}).Upload(ctx, dest, "wal", strings.NewReader("x"), 1); !errors.Is(err, ErrNotS3Destination) {
		t.Errorf("s3 only path: %v", err)
	}

	_, private := azureFixture(t, false)
	if err := r.Test(ctx, private); !errors.Is(err, ErrAzureBadEndpoint) {
		t.Errorf("plain http without opt in: %v", err)
	}
	private.Endpoint = strings.Replace(private.Endpoint, "http://", "https://", 1)
	if err := r.Test(ctx, private); !errors.Is(err, netguard.ErrBlockedAddress) {
		t.Errorf("loopback without opt in: %v", err)
	}
}

func TestAzureBlobUploadHonoursSpeedCap(t *testing.T) {
	_, dest := azureFixture(t, true)
	SetUploadLimit(func() int { return 1 })
	t.Cleanup(func() { SetUploadLimit(func() int { return 0 }) })
	start := time.Now()
	if err := (Routed{}).Upload(context.Background(), dest, "slow.sql", strings.NewReader(strings.Repeat("x", 256)), -1); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took < 240*time.Millisecond {
		t.Errorf("256 bytes at 1 KB/s took %v, want about 250ms", took)
	}
}
