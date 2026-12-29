package deploy

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestPipeline_DeployStatic_FailedRedeployKeepsLiveFiles(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("file permissions do not stop root")
	}
	p := New(&fakeBuilder{}, &fakeServiceStore{}, WithStaticSiteStore(&fakeStaticSiteStore{}), WithStaticRootDir(t.TempDir()))
	sourceDir := t.TempDir()
	writeTree(t, sourceDir, map[string]string{"dist/index.html": "v1"})
	req := Request{ServiceName: "docs", Service: staticService(), SourceDir: sourceDir, CommitSHA: "abc"}
	live, err := p.Deploy(context.Background(), req, nil)
	if err != nil {
		t.Fatalf("first deploy: %v", err)
	}
	writeTree(t, sourceDir, map[string]string{"dist/zz.html": "new"})
	if err := os.Chmod(filepath.Join(sourceDir, "dist", "zz.html"), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Deploy(context.Background(), req, nil); err == nil {
		t.Fatal("redeploy with an unreadable file succeeded")
	}
	got, err := os.ReadFile(filepath.Clean(filepath.Join(live, "index.html")))
	if err != nil || string(got) != "v1" {
		t.Errorf("live index.html = %q (%v), want v1", got, err)
	}
}
