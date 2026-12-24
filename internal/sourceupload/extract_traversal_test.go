package sourceupload

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"testing"
)

func tgz(t *testing.T, hdr tar.Header, body string) *bytes.Reader {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	hdr.Size = int64(len(body))
	if err := tw.WriteHeader(&hdr); err != nil {
		t.Fatal(err)
	}
	_, _ = tw.Write([]byte(body))
	_ = tw.Close()
	_ = gz.Close()
	return bytes.NewReader(buf.Bytes())
}

func TestExtractRefusesEscapingEntries(t *testing.T) {
	cases := []tar.Header{
		{Name: "../evil", Typeflag: tar.TypeReg, Mode: 0o644},
		{Name: "a/../../evil", Typeflag: tar.TypeReg, Mode: 0o644},
		{Name: "/etc/evil", Typeflag: tar.TypeReg, Mode: 0o644},
		{Name: "link", Typeflag: tar.TypeSymlink, Linkname: "/etc"},
		{Name: "hard", Typeflag: tar.TypeLink, Linkname: "../x"},
	}
	for _, h := range cases {
		dest := t.TempDir()
		_, err := Extract(context.Background(), tgz(t, h, "x"), dest, Limits{})
		if !errors.Is(err, ErrUnsafeArchive) {
			t.Errorf("%q: want ErrUnsafeArchive, got %v", h.Name, err)
		}
	}
}
