package addons

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/glincker/levelrail/internal/plugin"
)

// ParsePrivateKey decodes a base64 ed25519 private key (64 bytes) or seed (32 bytes) read from a key file.
func ParsePrivateKey(b64 string) (ed25519.PrivateKey, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil {
		return nil, errors.New("addons: the signing key is not base64")
	}
	switch len(raw) {
	case ed25519.SeedSize:
		return ed25519.NewKeyFromSeed(raw), nil
	case ed25519.PrivateKeySize:
		// A 64-byte key whose public half does not match its seed would sign with a key nobody can verify.
		priv := ed25519.NewKeyFromSeed(raw[:ed25519.SeedSize])
		if !bytes.Equal(priv, raw) {
			return nil, errors.New("addons: the signing key is inconsistent: its public half does not match its seed")
		}
		return priv, nil
	}
	return nil, fmt.Errorf("addons: the signing key must be %d or %d raw bytes", ed25519.SeedSize, ed25519.PrivateKeySize)
}

// SignPackFile signs the manifest of an encoded pack and returns the pack with publisher_key_id and manifest_signature set.
func SignPackFile(data []byte, priv ed25519.PrivateKey, keyID string) ([]byte, error) {
	if strings.TrimSpace(keyID) == "" {
		return nil, errors.New("addons: a publisher key id is required")
	}
	pkg, err := DecodePack(data)
	if err != nil {
		return nil, err
	}
	if _, err := ParseManifest(pkg.ManifestRaw, DefaultLimits()); err != nil {
		return nil, err
	}
	return EncodeSignedPack(pkg, keyID, SignManifest(priv, pkg.ManifestRaw))
}

// VerifyPackFile runs the checks an offline install does before it writes anything: signature, trusted key,
// key-to-publisher binding, the size cap and the per-file hash and count checks of InstallFile. Revocation applies
// only through idx. A pack with no signature fails closed.
func VerifyPackFile(data []byte, keys []plugin.TrustedKey, idx *Index) (Manifest, FileSigner, error) {
	if lim := DefaultLimits(); (lim.MaxPackBytes > 0 && int64(len(data)) > lim.MaxPackBytes) || int64(len(data)) > hardMaxPackBytes {
		return Manifest{}, FileSigner{}, fmt.Errorf("%w: pack file", ErrTooLarge)
	}
	pkg, keyID, sig, err := decodePackDoc(data)
	if err != nil {
		return Manifest{}, FileSigner{}, err
	}
	if keyID == "" || sig == "" {
		return Manifest{}, FileSigner{}, fmt.Errorf("%w: the pack file carries no signature", ErrBadSignature)
	}
	if _, err := VerifyOffline(keys, keyID, pkg.ManifestRaw, sig, idx); err != nil {
		return Manifest{}, FileSigner{}, err
	}
	m, err := ParseManifest(pkg.ManifestRaw, DefaultLimits())
	if err != nil {
		return Manifest{}, FileSigner{}, err
	}
	if err := bindFileSigner(m, keyID, keys, idx); err != nil {
		return Manifest{}, FileSigner{}, err
	}
	if err := checkPackFiles(m, pkg); err != nil {
		return Manifest{}, FileSigner{}, err
	}
	return m, FileSigner{KeyID: keyID, Publisher: m.Publisher}, nil
}

// PackSignerHint returns the key id and publisher a pack claims, so a verify against one explicit root can name it.
func PackSignerHint(data []byte) (keyID, publisher string) {
	pkg, id, _, err := decodePackDoc(data)
	if err != nil {
		return "", ""
	}
	m, err := ParseManifest(pkg.ManifestRaw, DefaultLimits())
	if err != nil {
		return id, ""
	}
	return id, m.Publisher
}
