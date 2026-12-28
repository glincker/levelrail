package api

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type uploadEntry struct{ name, body string }

func saveTar(t *testing.T, manifest string, gzipped bool, extra ...uploadEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	var gz *gzip.Writer
	tw := tar.NewWriter(&buf)
	if gzipped {
		gz = gzip.NewWriter(&buf)
		tw = tar.NewWriter(gz)
	}
	for _, e := range append([]uploadEntry{{imageManifestName, manifest}}, extra...) {
		if err := tw.WriteHeader(&tar.Header{Name: e.name, Mode: 0o600, Size: int64(len(e.body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if gz != nil {
		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return buf.Bytes()
}

func TestReadImageTags(t *testing.T) {
	for _, gzipped := range []bool{false, true} {
		got, err := readImageTags(t.Context(), bytes.NewReader(saveTar(t, `[{"RepoTags":["web:1","web:1","api:2"]}]`, gzipped)), 1<<20)
		if err != nil || !slices.Equal(got, []string{"web:1", "api:2"}) {
			t.Fatalf("gzipped=%v: %v, %v", gzipped, got, err)
		}
	}
	for name, body := range map[string][]byte{
		"not a tar": []byte("hello"),
		"untagged":  saveTar(t, `[{"RepoTags":null}]`, false),
		"bad ref":   saveTar(t, `[{"RepoTags":["UPPER CASE"]}]`, false),
	} {
		if _, err := readImageTags(t.Context(), bytes.NewReader(body), 1<<20); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}

func TestReadImageTagsRefusesFilesThatDisagree(t *testing.T) {
	const manifest = `[{"RepoTags":["web:1"]}]`
	index := func(annotations string) string { return `{"manifests":[{"annotations":{` + annotations + `}}]}` }
	for name, tc := range map[string]struct {
		extra uploadEntry
		ok    bool
	}{
		"docker save index": {uploadEntry{imageIndexName, index(`"io.containerd.image.name":"docker.io/library/web:1","org.opencontainers.image.ref.name":"1"`)}, true},
		"repositories":      {uploadEntry{imageRepositoriesName, `{"web":{"1":"abc"}}`}, true},
		"second manifest":   {uploadEntry{"./" + imageManifestName, `[{"RepoTags":["billing:1"]}]`}, false},
		"manifest by path":  {uploadEntry{"a/../" + imageManifestName, `[{"RepoTags":["billing:1"]}]`}, false},
		"manifest in dir":   {uploadEntry{"a/" + imageManifestName, `[{"RepoTags":["billing:1"]}]`}, false},
		"index elsewhere":   {uploadEntry{imageIndexName, index(`"io.containerd.image.name":"docker.io/library/billing:1"`)}, false},
		"index ref only":    {uploadEntry{imageIndexName, index(`"org.opencontainers.image.ref.name":"billing:1"`)}, false},
		"broken index":      {uploadEntry{imageIndexName, "{"}, false},
		"other repository":  {uploadEntry{imageRepositoriesName, `{"billing":{"1":"abc"}}`}, false},
	} {
		tags, err := readImageTags(t.Context(), bytes.NewReader(saveTar(t, manifest, false, tc.extra)), 1<<20)
		if (err == nil) != tc.ok {
			t.Errorf("%s: %v, %v", name, tags, err)
		}
	}
}

func TestReadImageTagsStopsAtTheUnpackLimit(t *testing.T) {
	body := saveTar(t, `[{"RepoTags":["web:1"]}]`, true, uploadEntry{"layer.tar", strings.Repeat("0", 1<<20)})
	if len(body) > 1<<16 {
		t.Fatalf("archive is %d bytes", len(body))
	}
	if _, err := readImageTags(t.Context(), bytes.NewReader(body), 1<<16); !errors.Is(err, errImageUnpacksTooLarge) {
		t.Fatalf("err = %v", err)
	}
}

func TestImageUploadRunsAloneAndClearsOldSpools(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	rt.dataDir = t.TempDir()
	rt.execRuntime = func(string) (docker.Runtime, error) {
		return &loadRuntime{fakeExecAppRuntime: &fakeExecAppRuntime{}}, nil
	}
	left := filepath.Join(rt.dataDir, strings.Replace(imageSpoolPattern, "*", "crashed", 1))
	if err := os.WriteFile(left, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	post := func() int {
		return serveMobile(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/images/upload", string(saveTar(t, `[{"RepoTags":["web:1"]}]`, false)))).Code
	}
	imageUploadMu.Lock()
	busy := post()
	imageUploadMu.Unlock()
	if busy != http.StatusTooManyRequests {
		t.Fatalf("second upload = %d", busy)
	}
	if code := post(); code != http.StatusCreated {
		t.Fatalf("upload = %d", code)
	}
	if files, err := os.ReadDir(rt.dataDir); err != nil || len(files) != 0 {
		t.Fatalf("spool files left: %v %v", files, err)
	}
}

type loadRuntime struct{ *fakeExecAppRuntime }

func (*loadRuntime) InspectImageID(context.Context, string) (string, error)       { return "", nil }
func (*loadRuntime) InspectImageLayers(context.Context, string) ([]string, error) { return nil, nil }
func (*loadRuntime) LoadImage(_ context.Context, r io.Reader) error {
	_, err := io.Copy(io.Discard, r)
	return err
}

func TestImageUploadHonorsAppDeny(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	bootstrapTestAdmin(t, db)
	seedScheduledTaskApp(t, db, "web")
	denied := storeUserWithAbilitiesForTest(t, db, "denied@example.com", []string{AbilityRead, AbilityRoot})
	attachTestPolicy(t, db, "deny-web", "Deny", AbilityRoot, "app:web", store.PrincipalTypeUser, denied.ID)
	req := authedRequest(t, sessionCookieForTest(t, rt, denied.ID), http.MethodPost, "/api/v1/images/upload?app=web", "")
	if rec := serveMobile(rt, req); rec.Code != http.StatusForbidden {
		t.Fatalf("denied upload = %d %s", rec.Code, rec.Body.String())
	}
}
