package main

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestReasonLines(t *testing.T) {
	point := apiclient.ProjectRestorePoint{ID: "rp_1", Status: "partial"}
	failed := point
	failed.RestoreStatus, failed.RestoreError = "failed", "target unreachable"
	failed.Items = []apiclient.ProjectRestorePointItem{
		{Kind: "database", Name: "orders", Status: "failed", Error: "dump failed"},
		{Kind: "volume", Name: "web", Volume: "data", Status: "succeeded", RestoreStatus: "failed", RestoreError: "no space"},
	}
	cred := registryCredentialResource{ID: "regcred_1", Name: "ecr"}
	broken := cred
	broken.LastRefreshError = "token denied"

	tests := []struct {
		name   string
		print  func(io.Writer)
		want   []string
		absent []string
	}{
		{"restore point show", func(w io.Writer) { printRestorePoints(w, failed, true) },
			[]string{"restore: failed: target unreachable", "database orders: failed: dump failed", "volume web/data restore: failed: no space"}, nil},
		{"restore point show without reasons", func(w io.Writer) { printRestorePoints(w, point, true) }, []string{"rp_1"}, []string{"restore:", "error:"}},
		{"restore point list stays one line", func(w io.Writer) { printRestorePoints(w, []apiclient.ProjectRestorePoint{failed}, false) }, []string{"rp_1"}, []string{"dump failed", "target unreachable"}},
		{"registry list", func(w io.Writer) { printRegistryCredentialsTable(w, []registryCredentialResource{broken}) }, []string{"ecr: refresh failed: token denied"}, nil},
		{"registry list without reason", func(w io.Writer) { printRegistryCredentialsTable(w, []registryCredentialResource{cred}) }, []string{"ecr"}, []string{"refresh failed"}},
		{"registry get", func(w io.Writer) { printRegistryCredentialHuman(w, broken) }, []string{"refresh error:  token denied"}, nil},
		{"registry get without reason", func(w io.Writer) { printRegistryCredentialHuman(w, cred) }, []string{"ecr"}, []string{"refresh error"}},
		{"auto upgrade", func(w io.Writer) {
			printUpgradeAutoStatus(w, &apiclient.UpgradeAutoStatus{State: "degraded", LastCheckError: "dns lookup failed"})
		}, []string{"check error: dns lookup failed"}, nil},
		{"auto upgrade without reason", func(w io.Writer) { printUpgradeAutoStatus(w, &apiclient.UpgradeAutoStatus{State: "ready"}) }, []string{"status: ready"}, []string{"check error"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			tt.print(&out)
			for _, w := range tt.want {
				if !strings.Contains(out.String(), w) {
					t.Errorf("output %q missing %q", out.String(), w)
				}
			}
			for _, a := range tt.absent {
				if strings.Contains(out.String(), a) {
					t.Errorf("output %q should not contain %q", out.String(), a)
				}
			}
		})
	}
}
