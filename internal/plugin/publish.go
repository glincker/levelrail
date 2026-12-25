package plugin

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
)

// Size caps a publisher's tools apply, the same ones the server applies.
const (
	MaxManifestBytes = maxManifestBytes
	MaxIndexBytes    = maxIndexBytes
)

const maxKeyFileBytes = 1 << 10

// PlaceholderDigest stands for an image that has not been pinned yet.
var PlaceholderDigest = "sha256:" + strings.Repeat("0", 64)

// GenerateKeyFile writes a new ed25519 seed to a file that must not exist yet
// and returns only the public half.
func GenerateKeyFile(path string) (ed25519.PublicKey, error) {
	// ref: 5cdfc016b389
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // the operator chooses the path
	if err != nil {
		return nil, err
	}
	if _, err := f.WriteString(base64.StdEncoding.EncodeToString(priv.Seed()) + "\n"); err != nil {
		_ = f.Close()
		return nil, err
	}
	return pub, f.Close()
}

// ReadKeyFile loads a key written by GenerateKeyFile. Errors never carry the file's content.
func ReadKeyFile(path string) (ed25519.PrivateKey, error) {
	f, err := os.Open(path) //nolint:gosec // the operator's own key file
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, maxKeyFileBytes+1))
	if err != nil {
		return nil, err
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("%s is not a base64 ed25519 seed", path)
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

// NewIndexKey names a publisher key inside an index.
func NewIndexKey(pub ed25519.PublicKey, name string) IndexKey {
	return IndexKey{KeyID: Fingerprint(pub), Name: name, PublicKey: base64.StdEncoding.EncodeToString(pub)}
}

// Put adds or replaces one listing and the publisher key that signs it.
func (idx *Index) Put(e Entry, key IndexKey) error {
	if key.KeyID != e.PublisherKeyID {
		return errors.New("plugin: the publisher key does not match the entry")
	}
	if i := slices.IndexFunc(idx.PublisherKeys, func(k IndexKey) bool { return k.KeyID == key.KeyID }); i >= 0 {
		idx.PublisherKeys[i] = key
	} else {
		idx.PublisherKeys = append(idx.PublisherKeys, key)
	}
	if i := slices.IndexFunc(idx.Plugins, func(p Entry) bool { return p.ID == e.ID }); i >= 0 {
		idx.Plugins[i] = e
	} else {
		idx.Plugins = append(idx.Plugins, e)
	}
	return nil
}
