package platformimport

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/sourceupload"
)

func cpanelFixture(t *testing.T, files map[string]string) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o600, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(tw.Close(), gz.Close()); err != nil {
		t.Fatal(err)
	}
	return &buf
}

func TestReadCPanelBackup(t *testing.T) {
	const top = "backup-1.1.2026_00-00-00_acct/"
	p, err := ReadCPanelBackup(context.Background(), cpanelFixture(t, map[string]string{
		top + "cp/acct":                                  "DNS=example.com",
		top + "userdata/main":                            "main_domain: example.com\naddon_domains:\n  shop.test: shop.example.com\nsub_domains:\n  - shop.example.com\n",
		top + "userdata/example.com":                     "documentroot: /home/acct/public_html\nphpversion: ea-php81\n",
		top + "userdata/shop.example.com":                "documentroot: /home/acct/public_html/shop\n",
		top + "homedir/public_html/index.php":            "abc",
		top + "homedir/public_html/shop/index.html":      "ab",
		top + "homedir/etc/example.com/passwd":           "info:x:1:1::/home/acct/mail/example.com/info:/bin/false\n",
		top + "homedir/mail/example.com/info/cur/1.mail": "hello",
		top + "mysql/acct_wp.sql":                        "-- dump",
		top + "cron/acct":                                "MAILTO=a@example.com\n# note\n* * * * * php x.php\n",
	}), sourceupload.CleanEntry)
	if err != nil {
		t.Fatal(err)
	}
	if p.Account != "acct" || p.PrimaryDomain != "example.com" || len(p.Sites) != 2 {
		t.Fatalf("plan = %+v", p)
	}
	main, addon := p.Sites[0], p.Sites[1]
	if main.Domain != "example.com" || main.Files != 1 || main.Bytes != 3 || main.PHPVersion != "ea-php81" {
		t.Errorf("main = %+v", main)
	}
	if addon.Domain != "shop.test" || addon.Kind != "addon" || addon.Files != 1 || addon.DocumentRoot != "public_html/shop" {
		t.Errorf("addon = %+v", addon)
	}
	if len(p.Databases) != 1 || p.Databases[0].Name != "acct_wp" || len(p.Mailboxes) != 1 || p.Mailboxes[0].Address != "info@example.com" || p.Mailboxes[0].Bytes != 5 {
		t.Errorf("databases %+v mailboxes %+v", p.Databases, p.Mailboxes)
	}
	if joined := strings.Join(p.NotMoved, "\n"); !strings.Contains(joined, "1 cron job(s)") || !strings.Contains(joined, "1 mailbox(es)") {
		t.Errorf("not moved = %q", joined)
	}
}

func TestReadCPanelBackupRefuses(t *testing.T) {
	_, err := ReadCPanelBackup(context.Background(), cpanelFixture(t, map[string]string{"x/../../etc/passwd": "x"}), sourceupload.CleanEntry)
	if !errors.Is(err, sourceupload.ErrUnsafeArchive) {
		t.Errorf("traversal: %v", err)
	}
	_, err = ReadCPanelBackup(context.Background(), cpanelFixture(t, map[string]string{"site/index.html": "x"}), sourceupload.CleanEntry)
	if !errors.Is(err, ErrNotCPanelBackup) {
		t.Errorf("plain archive: %v", err)
	}
}
