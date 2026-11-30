package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBuildGKERequestReadsKeyFromFile(t *testing.T) {
	dir := t.TempDir()
	write := func(n, v string) string {
		p := filepath.Join(dir, n)
		if err := os.WriteFile(p, []byte(v), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	f := gkeFlags{server: "https://1.2.3.4", caFile: write("ca.pem", "PEM"), keyFile: write("key.json", `{"a":1}`)}
	req, err := buildGKERequest("g1", f)
	if err != nil || req.Auth != "gcp_gke" || req.GKE.ServiceAccountKey != `{"a":1}` || req.CA != "PEM" {
		t.Fatalf("req = %+v err = %v", req, err)
	}
	f.eks = true
	if _, err := buildGKERequest("g1", f); err == nil {
		t.Fatal("--eks with --gke should be refused")
	}
	f.eks, f.keyFile = false, ""
	if _, err := buildGKERequest("g1", f); err == nil {
		t.Fatal("missing key file should be refused")
	}
}
