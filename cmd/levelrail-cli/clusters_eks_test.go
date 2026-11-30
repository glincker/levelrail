package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBuildEKSRequestReadsSecretsFromFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(n, v string) string {
		p := filepath.Join(dir, n)
		if err := os.WriteFile(p, []byte(v), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	f := eksFlags{ //nolint:gosec // AWS documented example key
		server: "https://x.eks.amazonaws.com", caFile: write("ca.pem", "PEM"), region: "eu-west-1", cluster: "prod",
		keyID: "AKIAIOSFODNN7EXAMPLE", secretFile: write("sec", "s3cret\n"), sessionFile: write("sess", "tok\n"),
	}
	req, err := buildEKSRequest("c1", f)
	if err != nil || req.Auth != "aws_eks" || req.EKS.SecretAccessKey != "s3cret" || req.EKS.SessionToken != "tok" || req.CA != "PEM" {
		t.Fatalf("req = %+v err = %v", req, err)
	}
	f.kubeconfig = "kc"
	if _, err := buildEKSRequest("c1", f); err == nil {
		t.Fatal("kubeconfig with --eks should be refused")
	}
	f.kubeconfig, f.secretFile = "", ""
	if _, err := buildEKSRequest("c1", f); err == nil {
		t.Fatal("missing secret file should be refused")
	}
}
