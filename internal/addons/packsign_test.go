package addons

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/plugin"
)

func unsignedPack(t *testing.T, version string) []byte {
	t.Helper()
	files := map[string][]byte{"common.json": []byte(fetchBody)}
	data, err := EncodePack(Package{ManifestRaw: langManifest(version, files), Files: files})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func rootKeys(pub ed25519.PublicKey) []plugin.TrustedKey {
	return []plugin.TrustedKey{{KeyID: "k1", Name: "levelrail", PublicKey: base64.StdEncoding.EncodeToString(pub)}}
}

func TestSignedPackVerifiesAndInstalls(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	signed, err := SignPackFile(unsignedPack(t, "1.0.0"), priv, "k1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodePack(signed); err != nil {
		t.Fatal(err)
	}
	keys := rootKeys(pub)
	if _, s, err := VerifyPackFile(signed, keys, nil); err != nil || s.KeyID != "k1" {
		t.Fatalf("verify: %v %+v", err, s)
	}
	if _, _, err := InstallFile(fileStore(t), signed, keys, nil, DefaultLimits(), false); err != nil {
		t.Fatalf("install: %v", err)
	}
}

func TestSignedPackFailsClosed(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	otherPub, _, _ := ed25519.GenerateKey(nil)
	signed, err := SignPackFile(unsignedPack(t, "1.0.0"), priv, "k1")
	if err != nil {
		t.Fatal(err)
	}
	st := fileStore(t)
	if _, _, err := InstallFile(st, signed, rootKeys(otherPub), nil, DefaultLimits(), false); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("different root: %v", err)
	}
	// A signature made for 1.0.0 must not carry over to a manifest edited to 9.9.9.
	tampered := unsignedPack(t, "9.9.9")
	pkg, _ := DecodePack(tampered)
	_, _, sig, _ := decodePackDoc(signed)
	forged, err := EncodeSignedPack(pkg, "k1", sig)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := InstallFile(st, forged, rootKeys(pub), nil, DefaultLimits(), false); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("tampered manifest: %v", err)
	}
	if _, _, err := InstallFile(st, unsignedPack(t, "1.0.0"), rootKeys(pub), nil, DefaultLimits(), false); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("missing signature: %v", err)
	}
	if _, _, err := VerifyPackFile(unsignedPack(t, "1.0.0"), rootKeys(pub), nil); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("verify unsigned: %v", err)
	}
}

func TestSignedPackDowngradeRefused(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	keys := rootKeys(pub)
	st := fileStore(t)
	newer, _ := SignPackFile(unsignedPack(t, "2.0.0"), priv, "k1")
	older, _ := SignPackFile(unsignedPack(t, "1.0.0"), priv, "k1")
	if _, _, err := InstallFile(st, newer, keys, nil, DefaultLimits(), false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := InstallFile(st, older, keys, nil, DefaultLimits(), false); !errors.Is(err, ErrDowngrade) {
		t.Fatalf("downgrade: %v", err)
	}
}

func TestVerifyPackFileRunsInstallFileChecks(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	keys := rootKeys(pub)
	manifest := langManifest("1.0.0", map[string][]byte{"common.json": []byte(fetchBody)})
	sig := SignManifest(priv, manifest)
	cases := map[string]map[string][]byte{
		"replaced": {"common.json": []byte(`{"x":"evil"}`)},
		"added":    {"common.json": []byte(fetchBody), "extra.json": []byte("{}")},
	}
	for name, f := range cases {
		data, err := EncodeSignedPack(Package{ManifestRaw: manifest, Files: f}, "k1", sig)
		if err != nil {
			t.Fatal(err)
		}
		_, _, verr := VerifyPackFile(data, keys, nil)
		_, _, ierr := InstallFile(fileStore(t), data, keys, nil, DefaultLimits(), false)
		if !errors.Is(verr, ErrHash) || !errors.Is(ierr, ErrHash) {
			t.Fatalf("%s: verify=%v install=%v", name, verr, ierr)
		}
	}
}

func TestParsePrivateKeyRejectsMismatchedHalves(t *testing.T) {
	_, priv, _ := ed25519.GenerateKey(nil)
	if _, err := ParsePrivateKey(base64.StdEncoding.EncodeToString(priv)); err != nil {
		t.Fatalf("valid key: %v", err)
	}
	bad := append(ed25519.PrivateKey{}, priv...)
	bad[40] ^= 0xff
	if _, err := ParsePrivateKey(base64.StdEncoding.EncodeToString(bad)); err == nil {
		t.Fatal("mismatched public half accepted")
	}
}

func TestParsePrivateKeyForms(t *testing.T) {
	seed := make([]byte, ed25519.SeedSize)
	if _, err := ParsePrivateKey(base64.StdEncoding.EncodeToString(seed)); err != nil {
		t.Fatal(err)
	}
	if _, err := ParsePrivateKey("AAAA"); err == nil {
		t.Fatal("short key accepted")
	}
	if _, err := SignPackFile(unsignedPack(t, "1.0.0"), ed25519.NewKeyFromSeed(seed), " "); err == nil {
		t.Fatal("blank key id accepted")
	}
}
