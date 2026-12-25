package unsaveddata

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"testing"
)

func tarOf(t *testing.T, entries []tar.Header, bodies map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, h := range entries {
		if h.Typeflag == tar.TypeReg {
			h.Size = int64(len(bodies[h.Name]))
		}
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			if _, err := tw.Write([]byte(bodies[h.Name])); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func gzipped(t *testing.T, raw []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestRepackSum(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	src := tarOf(t, []tar.Header{
		{Name: "content/", Typeflag: tar.TypeDir, Mode: 0o2775, Uid: 1000, Gid: 1000},
		{Name: "content/a", Typeflag: tar.TypeReg, Mode: 0o644, Uid: 1000},
		{Name: "content/b", Typeflag: tar.TypeLink, Linkname: "content/a", Mode: 0o644, Uid: 1000},
		{Name: "content/theme", Typeflag: tar.TypeSymlink, Linkname: "/var/lib/ghost/current"},
	}, map[string]string{"content/a": "hello"})
	var out bytes.Buffer
	want, err := Repack(ctx, &out, bytes.NewReader(src), "/var/lib/ghost/content")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := SumArchive(ctx, &out); err != nil || !got.Equal(want) || want.Files != 2 {
		t.Fatalf("round trip = %v, %v, want %v", got, err, want)
	}
	// Another archiver may list the hard link first and the entries in another order.
	entries := func(body string, uid int) []byte {
		return gzipped(t, tarOf(t, []tar.Header{
			{Name: "./theme", Typeflag: tar.TypeSymlink, Linkname: "/var/lib/ghost/current"},
			{Name: "./b", Typeflag: tar.TypeReg, Mode: 0o644, Uid: uid},
			{Name: "./a", Typeflag: tar.TypeLink, Linkname: "./b", Mode: 0o644, Uid: uid},
			{Name: "./", Typeflag: tar.TypeDir, Mode: 0o2775, Uid: 1000, Gid: 1000},
		}, map[string]string{"./b": body}))
	}
	for _, tc := range []struct {
		name  string
		body  string
		uid   int
		equal bool
	}{{"same", "hello", 1000, true}, {"other content", "hellO", 1000, false}, {"other owner", "hello", 0, false}} {
		got, err := SumArchive(ctx, bytes.NewReader(entries(tc.body, tc.uid)))
		if err != nil || got.Equal(want) != tc.equal {
			t.Errorf("%s: %v, %v against %v", tc.name, got, err, want)
		}
	}
	pipe := tarOf(t, []tar.Header{{Name: "content/p", Typeflag: tar.TypeFifo}}, nil)
	if _, err := Repack(ctx, &out, bytes.NewReader(pipe), "/content"); !errors.Is(err, ErrSpecialFile) {
		t.Errorf("pipe: err = %v", err)
	}
}
