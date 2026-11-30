package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBuildAKSRequestReadsSecretFromFile(t *testing.T) {
	dir := t.TempDir()
	write := func(n, v string) string {
		p := filepath.Join(dir, n)
		if err := os.WriteFile(p, []byte(v), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	f := aksFlags{
		server: "https://x.azmk8s.io", caFile: write("ca.pem", "PEM"), secretFile: write("s.txt", "sec\n"),
		tenant: "t", clientID: "c",
	}
	req, err := buildAKSRequest("a1", f)
	if err != nil || req.Auth != "azure_aks" || req.AKS.ClientSecret != "sec" || req.AKS.TenantID != "t" || req.CA != "PEM" {
		t.Fatalf("req = %+v err = %v", req, err)
	}
	f.gke = true
	if _, err := buildAKSRequest("a1", f); err == nil {
		t.Fatal("--gke with --aks should be refused")
	}
	f.gke, f.secretFile = false, ""
	if _, err := buildAKSRequest("a1", f); err == nil {
		t.Fatal("missing secret file should be refused")
	}
}
