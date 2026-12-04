package main

import (
	"io"
	"testing"

	"github.com/glincker/levelrail/internal/catalog"
)

func TestHealthContract(t *testing.T) {
	web := catalog.Manifest{Domains: []catalog.DomainPrompt{{}}}
	if checkHealthContract(web) == nil {
		t.Fatal("a web template without a healthcheck passed")
	}
	web.Healthcheck = &catalog.ManifestHealthcheck{}
	if err := checkHealthContract(web); err != nil {
		t.Fatal(err)
	}
	if err := checkHealthContract(catalog.Manifest{}); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"-dir", "../../internal/catalog/manifests"}, io.Discard, io.Discard); code != 0 {
		t.Fatalf("shipped templates fail validation, exit %d", code)
	}
}
