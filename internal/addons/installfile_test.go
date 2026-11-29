package addons

import (
	"crypto/ed25519"
	"errors"
	"testing"
)

func filePack(t *testing.T, signer ed25519.PrivateKey, keyID string) []byte {
	t.Helper()
	files := map[string][]byte{"common.json": []byte(fetchBody)}
	man := langManifest("1.0.0", files)
	pkg := Package{ManifestRaw: man, Files: files}
	data, err := EncodeSignedPack(pkg, keyID, SignManifest(signer, man))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func fileStore(t *testing.T) *Store {
	t.Helper()
	st, err := NewStore(t.TempDir(), 2, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestInstallFileGoodPackInstalls(t *testing.T) {
	f := newFixture(t)
	idx, _ := f.index(t, 1, langManifest("1.0.0", map[string][]byte{"common.json": []byte(fetchBody)}), "1.0.0")
	data := filePack(t, f.pubPriv, f.keyID)
	in, _, err := InstallFile(fileStore(t), data, KeysFromIndex(idx), &idx, DefaultLimits(), false)
	if err != nil || in.ID != "lang-de" || in.Version != "1.0.0" {
		t.Fatalf("install: %v %+v", err, in)
	}
}

func TestInstallFileRefusesUnsignedAndWrongSignature(t *testing.T) {
	f := newFixture(t)
	idx, _ := f.index(t, 1, langManifest("1.0.0", map[string][]byte{"common.json": []byte(fetchBody)}), "1.0.0")
	keys := KeysFromIndex(idx)
	unsigned, err := EncodePack(Package{ManifestRaw: langManifest("1.0.0", map[string][]byte{"common.json": []byte(fetchBody)}), Files: map[string][]byte{"common.json": []byte(fetchBody)}})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := InstallFile(fileStore(t), unsigned, keys, &idx, DefaultLimits(), false); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("unsigned: %v", err)
	}
	_, rogue, _ := ed25519.GenerateKey(nil)
	wrong := filePack(t, rogue, f.keyID)
	if _, _, err := InstallFile(fileStore(t), wrong, keys, &idx, DefaultLimits(), false); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("wrong signature: %v", err)
	}
	unknown := filePack(t, f.pubPriv, "not-a-trusted-key")
	if _, _, err := InstallFile(fileStore(t), unknown, keys, &idx, DefaultLimits(), false); !errors.Is(err, ErrUntrustedKey) {
		t.Fatalf("unknown key id: %v", err)
	}
	good := filePack(t, f.pubPriv, f.keyID)
	if _, _, err := InstallFile(fileStore(t), good, nil, nil, DefaultLimits(), false); !errors.Is(err, ErrUntrustedKey) {
		t.Fatalf("no trust list: %v", err)
	}
}

func TestInstallFileRefusesOversizeAndRevoked(t *testing.T) {
	f := newFixture(t)
	idx, _ := f.index(t, 1, langManifest("1.0.0", map[string][]byte{"common.json": []byte(fetchBody)}), "1.0.0")
	data := filePack(t, f.pubPriv, f.keyID)
	lim := DefaultLimits()
	lim.MaxPackBytes = int64(len(data)) - 1
	if _, _, err := InstallFile(fileStore(t), data, KeysFromIndex(idx), &idx, lim, false); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversize: %v", err)
	}
	idx.Revoked = []Revocation{{ID: "lang-de", Version: "1.0.0", Reason: "withdrawn"}}
	if _, _, err := InstallFile(fileStore(t), data, KeysFromIndex(idx), &idx, DefaultLimits(), false); !errors.Is(err, ErrRevoked) {
		t.Fatalf("revoked: %v", err)
	}
}
