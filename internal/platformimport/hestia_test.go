package platformimport

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/sourceupload"
)

func TestReadHestiaBackup(t *testing.T) {
	p, err := ReadHestiaBackup(context.Background(), cpanelFixture(t, map[string]string{
		"./web/example.com/hestia/web.conf":     "DOMAIN='example.com' ALIAS='www.example.com' BACKEND='PHP-8_2'\n",
		"./web/example.com/domain_data.tar.zst": "abc",
		"./db/acct_wp/hestia/db.conf":           "DB='acct_wp' MD5='secret-hash' TYPE='pgsql'\n",
		"./db/acct_wp/acct_wp.pgsql.sql.zst":    "dump",
		"./cron/cron.conf":                      "JOB='1' CMD='php x.php'\n",
		"./mail/example.com/hestia/mail.conf":   "DOMAIN='example.com'\n",
	}), sourceupload.CleanEntry)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Sites) != 1 || p.Sites[0].Backend != "PHP-8_2" || p.Sites[0].Bytes != 3 || len(p.Sites[0].Aliases) != 1 {
		t.Errorf("sites = %+v", p.Sites)
	}
	if len(p.Databases) != 1 || p.Databases[0].Engine != "postgres" || p.Databases[0].Bytes != 4 {
		t.Errorf("databases = %+v", p.Databases)
	}
	if joined := strings.Join(p.NotMoved, "\n"); p.CronJobs != 1 || !strings.Contains(joined, "1 mail domain(s)") || strings.Contains(joined, "secret-hash") {
		t.Errorf("plan = %+v", p)
	}
}

func TestReadHestiaBackupRefuses(t *testing.T) {
	_, err := ReadHestiaBackup(context.Background(), cpanelFixture(t, map[string]string{"web/../../etc/passwd": "x"}), sourceupload.CleanEntry)
	if !errors.Is(err, sourceupload.ErrUnsafeArchive) {
		t.Errorf("traversal: %v", err)
	}
	_, err = ReadHestiaBackup(context.Background(), cpanelFixture(t, map[string]string{"site/index.html": "x"}), sourceupload.CleanEntry)
	if !errors.Is(err, ErrNotHestiaBackup) {
		t.Errorf("plain archive: %v", err)
	}
}
