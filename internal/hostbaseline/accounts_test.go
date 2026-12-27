package hostbaseline

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestCollectAccounts(t *testing.T) {
	root := t.TempDir()
	if s := collectAccounts(root); s.Known {
		t.Errorf("no passwd = %s, want unknown", s.Data)
	}
	writeFixture(t, root, passwdPath, "# comment\nroot:x:0:0:Root Person:/root:/bin/bash\ndeploy:x:1000:1000::/home/deploy:/bin/sh\n")
	writeFixture(t, root, groupPath, "sudo:x:27:deploy\nroot:x:0:\n")
	writeFixture(t, root, "etc/shadow", "root:$6$secret:1::::::\n")
	writeFixture(t, root, sudoersDropIn+"/README.md", "ignored\n")

	s := collectAccounts(root)
	want := `{"users":["deploy","root"],"groups":["root","sudo"],"files":{},` +
		`"ids":{"deploy":"1000:1000","root":"0:0"},"members":{"root":"0:","sudo":"27:deploy"}}`
	if !s.Known || string(s.Data) != want {
		t.Fatalf("accounts = %v %s, want %s", s.Known, s.Data, want)
	}
	writeFixture(t, root, passwdPath, "root:x:0:0:Root Person:/root:/bin/bash\ndeploy:x:0:0::/home/deploy:/bin/sh\n")
	writeFixture(t, root, groupPath, "sudo:x:27:deploy,eve\nroot:x:0:\n")
	d := Diff(store.NodeSnapshot{"a": s}, store.NodeSnapshot{"a": collectAccounts(root)})
	if len(d) != 1 || !slices.Equal(d[0].Changed, []string{"group:sudo", "user:deploy"}) {
		t.Errorf("uid 0 and a new sudo member = %+v", d)
	}
	writeFixture(t, root, sudoersDropIn+"/90-deploy", "deploy ALL=(ALL) NOPASSWD:ALL\n")
	if after := collectAccounts(root); !after.Known || string(after.Data) == want {
		t.Errorf("a new sudoers file did not change the section: %s", after.Data)
	}
	// A directory where a file belongs fails to read even when the tests run as root.
	if err := os.MkdirAll(filepath.Join(root, sudoersPath), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if after := collectAccounts(root); after.Known {
		t.Errorf("unreadable sudoers = %s, want unknown", after.Data)
	}
}
