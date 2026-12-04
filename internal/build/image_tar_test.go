package build

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
)

func manifestTar(t *testing.T, manifest string) io.Reader {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	if err := tw.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o600, Size: int64(len(manifest))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(manifest)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return &buf
}

func TestSpoolVerifiedTarRequiresExactTag(t *testing.T) {
	const want = "reg.example:5000/app:v1"
	cases := map[string]struct {
		manifest string
		ok       bool
	}{
		"exact":         {`[{"RepoTags":["reg.example:5000/app:v1"]}]`, true},
		"default tag":   {`[{"RepoTags":["app:latest"]}]`, false},
		"other tag":     {`[{"RepoTags":["evil/other:v1"]}]`, false},
		"extra tag":     {`[{"RepoTags":["reg.example:5000/app:v1","evil/other:v1"]}]`, false},
		"second entry":  {`[{"RepoTags":["reg.example:5000/app:v1"]},{"RepoTags":["evil/other:v1"]}]`, false},
		"no tags":       {`[{"RepoTags":null}]`, false},
		"empty listing": {`[]`, false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f, err := spoolVerifiedTar(manifestTar(t, tc.manifest), want)
			if tc.ok {
				if err != nil {
					t.Fatal(err)
				}
				_ = f.Close()
				_ = os.Remove(f.Name())
				return
			}
			if !errors.Is(err, ErrImageTagMismatch) {
				t.Fatalf("err = %v, want a tag mismatch", err)
			}
		})
	}
}

func TestSpoolVerifiedTarRefusesMissingManifest(t *testing.T) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	_ = tw.Close()
	if _, err := spoolVerifiedTar(&buf, "app:v1"); !errors.Is(err, ErrImageTagMismatch) {
		t.Fatalf("err = %v", err)
	}
}

func TestSpoolVerifiedTarAcceptsOCILayoutWithoutManifest(t *testing.T) {
	const want = "reg.example:5000/app:v1"
	layout := [2]string{"oci-layout", `{"imageLayoutVersion":"1.0.0"}`}
	cases := map[string]struct {
		index   string
		wantErr string
	}{
		"full reference only": {`{"manifests":[{"annotations":{"org.opencontainers.image.ref.name":"reg.example:5000/app:v1"}}]}`, ""},
		"names the tag":       {`{"manifests":[{"annotations":{"io.containerd.image.name":"reg.example:5000/app:v1","org.opencontainers.image.ref.name":"v1"}}]}`, ""},
		"names no image":      {`{"manifests":[{"annotations":{}}]}`, "does not name"},
		"names another":       {`{"manifests":[{"annotations":{"io.containerd.image.name":"evil/other:v1"}}]}`, "want only"},
		"extra bare tag":      {`{"manifests":[{"annotations":{"io.containerd.image.name":"reg.example:5000/app:v1"}},{"annotations":{"org.opencontainers.image.ref.name":"v1"}}]}`, "want only"},
		"extra full ref":      {`{"manifests":[{"annotations":{"io.containerd.image.name":"reg.example:5000/app:v1"}},{"annotations":{"org.opencontainers.image.ref.name":"reg.example:5000/app:v1"}}]}`, ""},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f, err := spoolVerifiedTar(entriesTar(t, layout, [2]string{"index.json", tc.index}), want)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				_ = f.Close()
				_ = os.Remove(f.Name())
				return
			}
			if !errors.Is(err, ErrImageTagMismatch) || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want a tag mismatch containing %q", err, tc.wantErr)
			}
		})
	}
}

func TestSpoolVerifiedTarNamesTheRealCauseWhenNoManifest(t *testing.T) {
	_, err := spoolVerifiedTar(entriesTar(t, [2]string{"hello.txt", "x"}), "app:v1")
	if !errors.Is(err, ErrImageTagMismatch) || !strings.Contains(err.Error(), "neither manifest.json nor an OCI index.json") {
		t.Fatalf("err = %v", err)
	}
}

func entriesTar(t *testing.T, entries ...[2]string) io.Reader {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, e := range entries {
		if err := tw.WriteHeader(&tar.Header{Name: e[0], Mode: 0o600, Size: int64(len(e[1]))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(e[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return &buf
}

func TestSpoolVerifiedTarRejectsSmuggledNames(t *testing.T) {
	const want = "reg.example:5000/app:v1"
	good := [2]string{"manifest.json", `[{"RepoTags":["reg.example:5000/app:v1"]}]`}
	evil := `[{"RepoTags":["evil/other:v1"]}]`
	cases := map[string]struct {
		entries [][2]string
		ok      bool
	}{
		"buildkit shape":  {[][2]string{{"oci-layout", `{}`}, {"index.json", `{"manifests":[{"annotations":{"io.containerd.image.name":"reg.example:5000/app:v1","org.opencontainers.image.ref.name":"v1"}}]}`}, good}, true},
		"second manifest": {[][2]string{good, {"manifest.json", evil}}, false},
		"dot manifest":    {[][2]string{good, {"./manifest.json", evil}}, false},
		"index name":      {[][2]string{{"index.json", `{"manifests":[{"annotations":{"io.containerd.image.name":"evil/other:v1"}}]}`}, good}, false},
		"index ref":       {[][2]string{{"index.json", `{"manifests":[{"annotations":{"org.opencontainers.image.ref.name":"evil/other:v1"}}]}`}, good}, false},
		"repositories":    {[][2]string{good, {"repositories", `{"evil/other":{"v1":"x"}}`}}, false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f, err := spoolVerifiedTar(entriesTar(t, tc.entries...), want)
			if tc.ok {
				if err != nil {
					t.Fatal(err)
				}
				_ = f.Close()
				_ = os.Remove(f.Name())
				return
			}
			if !errors.Is(err, ErrImageTagMismatch) {
				t.Fatalf("err = %v, want a tag mismatch", err)
			}
		})
	}
}
