package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/cpbackup"
)

func TestEnableSavedDRConfigKeepsCopyAndCertChoices(t *testing.T) {
	st := cpbackup.Status{
		TargetID: "main", Recipients: []string{"r1"}, IncludeCerts: false,
		Copy: &cpbackup.CopyStatus{TargetID: "second"},
	}
	u := enableSavedDRConfig(st)
	if !u.Enabled || u.CopyTargetID != "second" || !u.ExcludeCerts || u.TargetID != "main" {
		t.Fatalf("update = %+v", u)
	}
	st = cpbackup.Status{IncludeCerts: true}
	if u := enableSavedDRConfig(st); u.ExcludeCerts || u.CopyTargetID != "" {
		t.Fatalf("update = %+v", u)
	}
}
