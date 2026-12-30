package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

type fakeTargetGetter struct {
	t   apiclient.BackupTargetResource
	err error
}

func (f fakeTargetGetter) GetBackupTarget(context.Context, string) (apiclient.BackupTargetResource, error) {
	return f.t, f.err
}

func TestPrintStandbyRestore(t *testing.T) {
	st := apiclient.ControlPlaneStandby{TargetID: "t1", ObjectKey: "cp-standby/inst-1/slot-b.db.age"}
	for name, c := range map[string]struct {
		getter fakeTargetGetter
		want   string
	}{
		"s3":         {fakeTargetGetter{t: apiclient.BackupTargetResource{Provider: "s3", Bucket: "bk", Endpoint: "https://s3.example.com"}}, "levelrail restore --from s3://bk/cp-standby/inst-1/ --identity <file> --endpoint 'https://s3.example.com'"},
		"no access":  {fakeTargetGetter{err: errors.New("forbidden")}, "--from s3://<bucket>/cp-standby/inst-1/ "},
		"not bucket": {fakeTargetGetter{t: apiclient.BackupTargetResource{Provider: "sftp"}}, "restore --from <file>"},
	} {
		var out bytes.Buffer
		printStandbyRestore(context.Background(), &out, c.getter, st)
		if !strings.Contains(out.String(), c.want) {
			t.Errorf("%s: got %q, want %q", name, out.String(), c.want)
		}
	}
}
