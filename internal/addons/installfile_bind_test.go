package addons

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/plugin"
)

// otherKeyIndex lists a second publisher key next to the fixture key; name is the second key's display name.
func otherKeyIndex(t *testing.T, f fixture, name string) (Index, ed25519.PrivateKey, string) {
	t.Helper()
	idx, _ := f.index(t, 1, langManifest("1.0.0", map[string][]byte{"common.json": []byte(fetchBody)}), "1.0.0")
	pub, priv, _ := ed25519.GenerateKey(nil)
	id := plugin.Fingerprint(pub)
	idx.PublisherKeys = append(idx.PublisherKeys, plugin.IndexKey{KeyID: id, Name: name, PublicKey: base64.StdEncoding.EncodeToString(pub)})
	return idx, priv, id
}

func TestInstallFileRefusesKeyOfAnotherPublisher(t *testing.T) {
	f := newFixture(t)
	idx, priv, id := otherKeyIndex(t, f, "mallory")
	data := filePack(t, priv, id)
	if _, _, err := InstallFile(fileStore(t), data, KeysFromIndex(idx), &idx, DefaultLimits(), false); !errors.Is(err, ErrUntrustedKey) {
		t.Fatalf("a key named for another publisher must be refused: %v", err)
	}
}

func TestInstallFileRefusesKeyNotBoundToTheListedAddon(t *testing.T) {
	f := newFixture(t)
	idx, priv, id := otherKeyIndex(t, f, "levelrail")
	data := filePack(t, priv, id)
	if _, _, err := InstallFile(fileStore(t), data, KeysFromIndex(idx), &idx, DefaultLimits(), false); !errors.Is(err, ErrUntrustedKey) {
		t.Fatalf("a key the index does not bind to lang-de must be refused: %v", err)
	}
}
