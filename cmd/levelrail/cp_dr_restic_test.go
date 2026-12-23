package main

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/cpbackup"
)

func TestEscrowCarriesRepositoryPasswords(t *testing.T) {
	read := escrowMaterialReader("", t.TempDir(), func(string) string { return "mk" },
		func() ([]byte, error) { return []byte(`[{"password":"pw"}]`), nil }, nil)
	got, err := read()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got.Files[cpbackup.ResticKeysFile], "pw") {
		t.Fatalf("files = %v", got.Files)
	}
}
