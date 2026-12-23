package store

import (
	"context"
	"strings"
	"testing"
)

func TestSaveStaticSite_KeepAppDomains(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "docs", Image: "x:1", Port: 80, Domains: []string{"api.example.com", "docs.example.com"}}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveStaticSite(ctx, StaticSite{Name: "docs", Domains: []string{"docs.example.com"}, RootDir: "/srv/docs", KeepAppDomains: true}); err != nil {
		t.Fatal(err)
	}
	site, err := db.GetStaticSite(ctx, "docs")
	if err != nil || strings.Join(site.Domains, ",") != "docs.example.com,api.example.com" {
		t.Fatalf("site = %+v, %v", site, err)
	}
}
