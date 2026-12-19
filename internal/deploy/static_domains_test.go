package deploy

import (
	"context"
	"slices"
	"testing"
)

func TestPipeline_DeployStatic_NormalizesDomainsAndKeepsAppDomains(t *testing.T) {
	staticStore := &fakeStaticSiteStore{}
	p := New(&fakeBuilder{}, &fakeServiceStore{}, WithStaticSiteStore(staticStore), WithStaticRootDir(t.TempDir()))
	sourceDir := t.TempDir()
	writeTree(t, sourceDir, map[string]string{"dist/index.html": "hi"})
	_, err := p.Deploy(context.Background(), Request{ServiceName: "docs", Service: staticService("Docs.Example.com.", "docs.example.com"), SourceDir: sourceDir, CommitSHA: "abc1234"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"docs.example.com"}; !slices.Equal(staticStore.saved.Domains, want) || !staticStore.saved.KeepAppDomains {
		t.Fatalf("saved = %+v, want domains %v with KeepAppDomains", staticStore.saved, want)
	}
}

func TestCanonicalStaticDomains_RejectsInvalid(t *testing.T) {
	if _, err := canonicalStaticDomains([]string{"bad host"}); err == nil {
		t.Fatal("want error for invalid domain")
	}
}

func TestDeployStaticBuilt_KeepsAppDomains(t *testing.T) {
	st := &fakeStaticSiteStore{}
	ex := &fakeExtractor{files: map[string]string{"index.html": "x"}}
	src := t.TempDir()
	writeTree(t, src, map[string]string{"package.json": "{}"})
	svc := builtService()
	svc.Domains = []string{"Docs.Example.com"}
	_, err := newBuiltPipeline(&fakeBuilder{}, st, ex, t.TempDir()).Deploy(context.Background(), Request{ServiceName: "docs", Service: svc, SourceDir: src, CommitSHA: "abc1234"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !st.saved.KeepAppDomains || !slices.Equal(st.saved.Domains, []string{"docs.example.com"}) {
		t.Fatalf("saved = %+v", st.saved)
	}
}
