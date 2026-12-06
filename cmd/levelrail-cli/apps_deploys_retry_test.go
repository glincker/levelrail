package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestPrintDeployCompareChangesShowsPackagesSizeAndMigrations(t *testing.T) {
	var b bytes.Buffer
	printDeployCompareChanges(&b, apiclient.DeployCompareChanges{
		Packages: apiclient.DeployComparePackages{
			State:   "ok",
			Added:   []apiclient.DeployComparePkg{{Name: "zlib", Version: "1.3"}},
			Changed: []apiclient.DeployComparePkgMod{{Name: "openssl", From: "3.0.1", To: "3.0.2"}},
		},
		ImageSize:  &apiclient.DeployCompareImageSize{FromBytes: 1 << 20, ToBytes: 2 << 20, DeltaBytes: 1 << 20},
		Migrations: []string{"A pre-deploy command runs before this release starts."},
	})
	for _, want := range []string{"packages: 1 added, 0 removed, 1 changed", "+ zlib 1.3", "~ openssl 3.0.1 -> 3.0.2", "image size: 1.0 MB -> 2.0 MB (+1.0 MB)", "migrations: A pre-deploy"} {
		if !strings.Contains(b.String(), want) {
			t.Fatalf("output missing %q:\n%s", want, b.String())
		}
	}
}

func TestPrintDeployAttemptDetailShowsRetryState(t *testing.T) {
	next := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	var b bytes.Buffer
	printDeployAttemptDetail(&b, deployAttemptResource{ID: "dep_2", ServiceName: "web", Status: "queued", RerunOf: "dep_1", Retry: &apiclient.DeployRetry{Attempt: 1, Max: 2, Code: "registry_rate_limited", NextAt: &next}})
	for _, want := range []string{"retry:    1 of 2, after registry_rate_limited, next at 2026-12-05T12:00:00Z", "rerun of: dep_1"} {
		if !strings.Contains(b.String(), want) {
			t.Fatalf("output missing %q:\n%s", want, b.String())
		}
	}
}
