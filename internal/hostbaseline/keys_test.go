package hostbaseline

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/glincker/levelrail/internal/store"
)

func testKeyLine(t *testing.T) (line, blob, fingerprint string) {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	k, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatalf("wrap key: %v", err)
	}
	blob = base64.StdEncoding.EncodeToString(k.Marshal())
	return k.Type() + " " + blob, blob, ssh.FingerprintSHA256(k)
}

func TestCollectSSHKeys(t *testing.T) {
	root := t.TempDir()
	if s := collectSSHKeys(root); s.Known {
		t.Errorf("no passwd = %s, want unknown", s.Data)
	}
	writeFixture(t, root, passwdPath, "root:x:0:0::/root:/bin/sh\n"+
		"deploy:x:1:1::/home/deploy:/bin/sh\n"+
		"link:x:2:2::/home/link:/bin/sh\n"+
		"none:x:3:3::/dev/null:/bin/false\n")
	writeFixture(t, root, "dev/null", "")
	line, blob, fp := testKeyLine(t)
	long := strings.Repeat("c", 200)
	writeFixture(t, root, "root/.ssh/authorized_keys", "# note\ncommand=\"/bin/true\" "+line+" laptop\nnot a key\n")
	writeFixture(t, root, "home/deploy/.ssh/authorized_keys", line+" "+long+"\n")
	if err := os.MkdirAll(filepath.Join(root, "home/link/.ssh"), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.Symlink(filepath.Join(root, passwdPath), filepath.Join(root, "home/link/.ssh/authorized_keys")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	s := collectSSHKeys(root)
	got := string(s.Data)
	if !s.Known || strings.Count(got, fp) != 2 || !strings.Contains(got, `"comment":"laptop"`) {
		t.Fatalf("keys = %v %s", s.Known, got)
	}
	if strings.Contains(got, blob) || strings.Contains(got, "/bin/true") {
		t.Errorf("key material or options kept: %s", got)
	}
	if strings.Contains(got, long) || !strings.Contains(got, long[:maxKeyComment]) {
		t.Errorf("comment not trimmed: %s", got)
	}
	if !strings.Contains(got, `"link":[{"type":"unsupported-file"}]`) {
		t.Errorf("symlinked key file was followed: %s", got)
	}

	// A directory where a file belongs is reported, not read.
	if err := os.MkdirAll(filepath.Join(root, "root/.ssh/authorized_keys2"), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if after := collectSSHKeys(root); !after.Known || !strings.Contains(string(after.Data), `"root":[{"type":"unsupported-file"}`) {
		t.Errorf("directory as key file = %v %s", after.Known, after.Data)
	}
}

func TestSSHKeysOptionsAreDrift(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, passwdPath, "root:x:0:0::/root:/bin/sh\n")
	line, _, fp := testKeyLine(t)
	snap := func(content string) store.NodeSnapshot {
		writeFixture(t, root, "root/.ssh/authorized_keys", content)
		return store.NodeSnapshot{"k": collectSSHKeys(root)}
	}
	restricted := "command=\"/bin/true\",no-pty " + line + "\n"
	before := snap(restricted)
	for name, content := range map[string]string{"options dropped": line + "\n", "plain copy added": restricted + line + "\n"} {
		if d := Diff(before, snap(content)); len(d) != 1 || !slices.Equal(d[0].Changed, []string{"key:root:" + fp}) {
			t.Errorf("%s = %+v", name, d)
		}
	}
	if d := Diff(before, snap(restricted)); len(d) != 0 {
		t.Errorf("same file = %+v", d)
	}
}

func TestSSHKeysOneUnreadableUserKeepsTheRest(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, passwdPath, "root:x:0:0::/root:/bin/sh\ndeploy:x:1:1::/home/deploy:/bin/sh\n")
	line, _, fp := testKeyLine(t)
	writeFixture(t, root, "root/.ssh/authorized_keys", line+"\n")
	writeFixture(t, root, "home/deploy/.ssh/authorized_keys", line+"\n")
	before := store.NodeSnapshot{"k": collectSSHKeys(root)}
	// A symlink loop fails to resolve even when the tests run as root.
	dir := filepath.Join(root, "home/deploy/.ssh")
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, dir); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	s := collectSSHKeys(root)
	if !s.Known || !strings.Contains(string(s.Data), fp) || !strings.Contains(string(s.Data), keyFileUnreadable) {
		t.Fatalf("keys = %v %s", s.Known, s.Data)
	}
	d := Diff(before, store.NodeSnapshot{"k": s})
	if len(d) != 1 || !slices.Equal(d[0].Added, []string{"key:deploy:" + keyFileUnreadable}) || len(d[0].Removed) != 0 {
		t.Errorf("diff = %+v, want the marker and no claimed removal", d)
	}
}
