package restore

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
)

type entry struct {
	name, link, body string
	kind             byte
	mode             int64
}

func makeTar(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := tar.NewWriter(&buf)
	for _, e := range entries {
		if e.kind == 0 {
			e.kind = tar.TypeReg
		}
		if err := w.WriteHeader(&tar.Header{Name: e.name, Linkname: e.link, Typeflag: e.kind, Mode: 0o600 | e.mode, Size: int64(len(e.body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

var room = Limits{Bytes: 1 << 20, Entries: 100}

func TestStageAcceptsAnExport(t *testing.T) {
	data := makeTar(t, entry{name: "data/", kind: tar.TypeDir}, entry{name: "data/db", body: "x"})
	vol := makeTar(t, entry{name: "./", kind: tar.TypeDir}, entry{name: "./bin", link: "/usr/bin", kind: tar.TypeSymlink})
	outer := makeTar(t,
		entry{name: "vm-data.tar", body: string(data)},
		entry{name: "settings.json", body: "{}"},
		entry{name: "volumes.json", body: `{"volumes":[{"name":"v1"}]}`},
		entry{name: "volumes/v1.tar", body: string(vol)})
	s, err := Stage(bytes.NewReader(outer), t.TempDir(), room)
	if err != nil || len(s.Volumes) != 1 || s.DataSize != 1 {
		t.Fatalf("got %+v, %v", s, err)
	}
}

func TestStageRefusesHostileArchives(t *testing.T) {
	ok := makeTar(t, entry{name: "data/db", body: "x"})
	withData := func(e ...entry) []byte { return makeTar(t, entry{name: "vm-data.tar", body: string(makeTar(t, e...))}) }
	withVolume := func(e ...entry) []byte {
		return makeTar(t, entry{name: "vm-data.tar", body: string(ok)}, entry{name: "volumes.json", body: `{"volumes":[{"name":"v"}]}`},
			entry{name: "volumes/v.tar", body: string(makeTar(t, e...))})
	}
	for name, raw := range map[string][]byte{
		"traversal":         withData(entry{name: "data/../../etc/x", body: "x"}),
		"absolute":          withData(entry{name: "/etc/x", body: "x"}),
		"outside data":      withData(entry{name: "etc/x", body: "x"}),
		"link out of data":  withData(entry{name: "data/l", link: "/etc", kind: tar.TypeSymlink}),
		"set id":            withData(entry{name: "data/s", body: "x", mode: 0o4000}),
		"through a link":    withVolume(entry{name: "l", link: "/etc", kind: tar.TypeSymlink}, entry{name: "l/x", body: "x"}),
		"replaces a link":   withVolume(entry{name: "l", link: "/etc/x", kind: tar.TypeSymlink}, entry{name: "l", body: "x"}),
		"hard link outside": withVolume(entry{name: "h", link: "../../etc/shadow", kind: tar.TypeLink}),
		"device":            withVolume(entry{name: "d", kind: tar.TypeChar}),
		"unknown entry":     makeTar(t, entry{name: "vm-data.tar", body: string(ok)}, entry{name: "extra"}),
		"bad volume name":   makeTar(t, entry{name: "vm-data.tar", body: string(ok)}, entry{name: "volumes/../x.tar"}),
		"cut short list":    makeTar(t, entry{name: "vm-data.tar", body: string(ok)}, entry{name: "volumes.json", body: `{"volumes":[{"name":"v"}]}`}),
		"no data":           makeTar(t, entry{name: "settings.json", body: "{}"}),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Stage(bytes.NewReader(raw), t.TempDir(), room); !errors.Is(err, ErrUnsafe) {
				t.Fatalf("err = %v", err)
			}
		})
	}
	if _, err := Stage(bytes.NewReader(makeTar(t, entry{name: "vm-data.tar", body: string(ok)})), t.TempDir(), Limits{Bytes: 0, Entries: 10}); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("size limit: %v", err)
	}
}

// sparseTar hand builds what Go's writer refuses to: one byte that reads as 1 MiB.
func sparseTar(t *testing.T) []byte {
	t.Helper()
	var records strings.Builder
	for _, kv := range []string{"GNU.sparse.numblocks=1", "GNU.sparse.map=0,1", "GNU.sparse.size=1048576"} {
		n := len(kv) + 3
		for n != len(fmt.Sprintf("%d %s\n", n, kv)) {
			n = len(fmt.Sprintf("%d %s\n", n, kv))
		}
		fmt.Fprintf(&records, "%d %s\n", n, kv)
	}
	ext := makeTar(t, entry{name: "x", body: records.String()})
	ext = ext[:len(ext)-1024]
	ext[156] = tar.TypeXHeader
	copy(ext[148:156], "        ")
	sum := 0
	for _, c := range ext[:512] {
		sum += int(c)
	}
	copy(ext[148:156], fmt.Sprintf("%06o\x00 ", sum))
	return append(ext, makeTar(t, entry{name: "data/s", body: "x"})...)
}

func TestStageRefusesSparseAndDropsTheToken(t *testing.T) {
	outer := makeTar(t, entry{name: "vm-data.tar", body: string(sparseTar(t))})
	if _, err := Stage(bytes.NewReader(outer), t.TempDir(), Limits{Bytes: 1 << 30, Entries: 10}); !errors.Is(err, ErrUnsafe) || !strings.Contains(err.Error(), "sparse") {
		t.Fatalf("err = %v", err)
	}
	data := makeTar(t, entry{name: "data/desktop-token", body: "old"}, entry{name: "data/desktop-token.sha256", body: "sum"}, entry{name: "data/db", body: "x"})
	s, err := Stage(bytes.NewReader(makeTar(t, entry{name: "vm-data.tar", body: string(data)})), t.TempDir(), room)
	if err != nil || s.DataSize != 1 {
		t.Fatalf("got %+v, %v", s, err)
	}
}

func TestLimitsKeepAReserveOnTheMac(t *testing.T) {
	l := Limits{Bytes: 100, Reserve: 10}
	if got, err := l.Within(50); err != nil || got.Bytes != 40 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if _, err := l.Within(10); err == nil {
		t.Fatal("no space above the reserve must fail")
	}
}

func TestRoomForVMCountsBothCopies(t *testing.T) {
	l, s := Limits{Reserve: 10}, Staged{DataSize: 20, Volumes: []Volume{{Size: 20}}}
	if err := l.RoomForVM(89, s); err == nil {
		t.Fatal("twice the data plus the reserve is needed")
	}
	if err := l.RoomForVM(90, s); err != nil {
		t.Fatal(err)
	}
}
