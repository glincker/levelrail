package build

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"os"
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
