package addons

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/glincker/levelrail/internal/plugin"
	"github.com/glincker/levelrail/kit/semver"
)

// EncodeSignedPack builds a pack container that carries its publisher key id and manifest signature for an offline install.
func EncodeSignedPack(pkg Package, keyID, sig string) ([]byte, error) {
	raw, err := EncodePack(pkg)
	if err != nil {
		return nil, err
	}
	var d packDoc
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, err
	}
	d.KeyID, d.Signature = keyID, sig
	return json.Marshal(d)
}

// KeysFromIndex lists the publisher keys a verified index vouches for, as the trust list an offline install checks.
func KeysFromIndex(idx Index) []plugin.TrustedKey {
	out := make([]plugin.TrustedKey, 0, len(idx.PublisherKeys))
	for _, k := range idx.PublisherKeys {
		out = append(out, plugin.TrustedKey{KeyID: k.KeyID, Name: k.Name, PublicKey: k.PublicKey})
	}
	return out
}

// ErrDowngrade means a pack file is not newer than the installed version and no downgrade was allowed.
var ErrDowngrade = errors.New("addons: the pack is not newer than the installed version")

// FileSigner names who signed an installed pack file, for the audit trail.
type FileSigner struct {
	KeyID, Publisher string
}

// InstallFile installs a local pack container. The manifest must carry a valid signature from a key in keys,
// that key must belong to the manifest publisher and to any index entry for the same id, and the pack must not
// be revoked by idx or older than what is installed unless allowDowngrade is set. There is no unsigned path.
func InstallFile(st *Store, data []byte, keys []plugin.TrustedKey, idx *Index, lim Limits, allowDowngrade bool) (Installed, FileSigner, error) {
	var none FileSigner
	if (lim.MaxPackBytes > 0 && int64(len(data)) > lim.MaxPackBytes) || int64(len(data)) > hardMaxPackBytes {
		return Installed{}, none, fmt.Errorf("%w: pack file", ErrTooLarge)
	}
	pkg, keyID, sig, err := decodePackDoc(data)
	if err != nil {
		return Installed{}, none, err
	}
	if keyID == "" || sig == "" {
		return Installed{}, none, fmt.Errorf("%w: the pack file carries no signature", ErrBadSignature)
	}
	v, err := VerifyOffline(keys, keyID, pkg.ManifestRaw, sig, idx)
	if err != nil {
		return Installed{}, none, err
	}
	m, err := ParseManifest(pkg.ManifestRaw, DefaultLimits())
	if err != nil {
		return Installed{}, none, err
	}
	if err := bindFileSigner(m, keyID, keys, idx); err != nil {
		return Installed{}, none, err
	}
	signer := FileSigner{KeyID: keyID, Publisher: m.Publisher}
	if !allowDowngrade {
		if err := refuseNotNewer(st, m); err != nil {
			return Installed{}, signer, err
		}
	}
	if idx != nil {
		st.SetIndex(*idx)
	}
	in, err := st.Install(v, pkg)
	return in, signer, err
}

// bindFileSigner holds a file install to the same key-to-publisher and key-to-add-on bindings the online path enforces.
func bindFileSigner(m Manifest, keyID string, keys []plugin.TrustedKey, idx *Index) error {
	named := false
	for _, k := range keys {
		if k.KeyID == keyID && k.Name == m.Publisher {
			named = true
		}
	}
	if !named {
		return fmt.Errorf("%w: the signing key does not belong to publisher %q", ErrUntrustedKey, m.Publisher)
	}
	if idx == nil {
		return nil
	}
	for _, e := range idx.Addons {
		if e.ID == m.ID && e.PublisherKeyID != keyID {
			return fmt.Errorf("%w: the index binds %s to another publisher key", ErrUntrustedKey, m.ID)
		}
	}
	return nil
}

func refuseNotNewer(st *Store, m Manifest) error {
	list, err := st.List()
	if err != nil {
		return err
	}
	for _, in := range list {
		if in.ID != m.ID || in.Kind != m.Kind {
			continue
		}
		if c, ok := semver.Compare(m.Version, in.Version); !ok || c <= 0 {
			return fmt.Errorf("%w: %s is installed, the file has %s", ErrDowngrade, in.Version, m.Version)
		}
	}
	return nil
}
