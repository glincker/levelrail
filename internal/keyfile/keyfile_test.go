package keyfile

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"syscall"
	"testing"
)

type recFile struct {
	*os.File
	log *[]string
}

func (f recFile) Chmod(m os.FileMode) error { *f.log = append(*f.log, "chmod"); return f.File.Chmod(m) }
func (f recFile) Write(b []byte) (int, error) {
	*f.log = append(*f.log, "write")
	return f.File.Write(b)
}
func (f recFile) Sync() error  { *f.log = append(*f.log, "sync"); return f.File.Sync() }
func (f recFile) Close() error { *f.log = append(*f.log, "close"); return f.File.Close() }

type recFS struct {
	log     []string
	syncErr error
}

func (r *recFS) CreateTemp(dir, pattern string) (file, error) {
	r.log = append(r.log, "create")
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return nil, err
	}
	return recFile{File: f, log: &r.log}, nil
}
func (r *recFS) Rename(o, n string) error { r.log = append(r.log, "rename"); return os.Rename(o, n) }
func (r *recFS) Remove(n string) error    { r.log = append(r.log, "remove"); return os.Remove(n) }
func (r *recFS) SyncDir(d string) error {
	r.log = append(r.log, "syncdir")
	if r.syncErr != nil {
		return r.syncErr
	}
	return osFS{}.SyncDir(d)
}

func TestKeyfileWriteDurableOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "master.key")
	fs := &recFS{}
	if err := write(fs, path, []byte("secret")); err != nil {
		t.Fatalf("write: %v", err)
	}
	want := []string{"create", "chmod", "write", "sync", "close", "rename", "syncdir"}
	if !reflect.DeepEqual(fs.log, want) {
		t.Fatalf("call order = %v, want %v", fs.log, want)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o, want 600", st.Mode().Perm())
	}
	got, _ := os.ReadFile(path) //nolint:gosec // test temp path
	if string(got) != "secret" {
		t.Fatalf("content = %q", got)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatalf("temp file left behind: %v", entries)
	}
}

func TestKeyfileDirSyncFailureAfterRenameIsNotAnError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "backup-encryption.key")
	fs := &recFS{syncErr: errors.New("input/output error")}
	if err := write(fs, path, []byte("k")); err != nil {
		t.Fatalf("write after a successful rename returned %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "k" { //nolint:gosec // test temp path
		t.Fatalf("content = %q", got)
	}
}

func TestKeyfileDirSyncUnsupportedErrors(t *testing.T) {
	for _, err := range []error{syscall.EINVAL, syscall.ENOTSUP, syscall.EPERM, os.ErrInvalid} {
		if !dirSyncUnsupported(&os.PathError{Op: "sync", Path: "d", Err: err}) {
			t.Errorf("%v not tolerated", err)
		}
	}
	if dirSyncUnsupported(syscall.EIO) {
		t.Error("EIO tolerated")
	}
}
