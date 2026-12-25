package pipeline

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"testing"
)

func TestPreviewArtifactFile(t *testing.T) {
	png := append([]byte("\x89PNG\r\n\x1a\n"), 1, 2, 3)
	files := []struct{ name, body string }{
		{"out/a.log", "hello"},
		{"out/page.html", "<html><script>alert(1)</script></html>"},
		{"out/x.svg", `<svg onload="alert(1)"/>`},
		{"out/fake.html", string(png)},
		{"out/bin.txt", "a\x00b"},
		{"out/long.txt", "0123456789012345678901234567890123456789\u00e9tail"},
		{"out/big.png", string(png) + string(make([]byte, 64))},
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Name: "out/", Typeflag: tar.TypeDir})
	_ = tw.WriteHeader(&tar.Header{Name: "out/link", Typeflag: tar.TypeSymlink, Linkname: "a.log"})
	for _, f := range files {
		if err := tw.WriteHeader(&tar.Header{Name: f.name, Typeflag: tar.TypeReg, Size: int64(len(f.body)), Mode: 0o644}); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write([]byte(f.body))
	}
	_ = tw.Close()
	_ = gz.Close()

	got, truncated, err := ListArtifactFiles(context.Background(), bytes.NewReader(buf.Bytes()), 2)
	if err != nil || !truncated || len(got) != 2 || got[0] != (ArtifactFile{Path: "out/a.log", Size: 5}) {
		t.Fatalf("list = %+v, %v, %v", got, truncated, err)
	}

	const text = "text/plain; charset=utf-8"
	for _, tc := range []struct {
		name, contentType string
		dataLen           int
		truncated         bool
		wantErr           error
	}{
		{name: "out/a.log", contentType: text, dataLen: 5},
		{name: "out/page.html", contentType: text, dataLen: 38},
		{name: "out/x.svg", contentType: text, dataLen: 24},
		{name: "out/fake.html", contentType: "image/png", dataLen: len(png)},
		{name: "out/long.txt", contentType: text, dataLen: 40, truncated: true},
		{name: "out/bin.txt", wantErr: ErrArtifactNotPreviewable},
		{name: "out/big.png", wantErr: ErrArtifactPreviewTooLarge},
		{name: "out/link", wantErr: ErrArtifactFileNotFound},
		{name: "../etc/passwd", wantErr: ErrArtifactFileNotFound},
	} {
		p, err := PreviewArtifactFile(context.Background(), bytes.NewReader(buf.Bytes()), tc.name, 41)
		if !errors.Is(err, tc.wantErr) {
			t.Errorf("%s: err = %v, want %v", tc.name, err, tc.wantErr)
			continue
		}
		if p.ContentType != tc.contentType || len(p.Data) != tc.dataLen || p.Truncated != tc.truncated {
			t.Errorf("%s: got %q, %d bytes, truncated %v", tc.name, p.ContentType, len(p.Data), p.Truncated)
		}
	}
}
