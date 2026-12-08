package signed

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"filippo.io/age"
	"filippo.io/age/armor"
)

// Sealed bundle errors.
var (
	ErrPassphraseShort = errors.New("connprofile: the passphrase is shorter than the minimum")
	ErrSealedOpen      = errors.New("connprofile: could not open the sealed bundle, check the passphrase")
)

// maxScryptWorkFactor bounds the work an imported file can demand of this host.
const maxScryptWorkFactor = 18

// SealedPayload is what a passphrase bundle carries: the signed bundle and the
// values of the credential names it references, which a plain bundle never holds.
type SealedPayload struct {
	Bundle  Signed            `json:"bundle"`
	Secrets map[string]string `json:"secrets,omitempty"`
}

// Seal encrypts the payload with an age scrypt recipient and armors it. workFactor
// 0 keeps the age default; tests lower it to stay fast.
func Seal(passphrase string, minLen int, p SealedPayload, maxBytes, workFactor int) ([]byte, error) {
	// ref: 80fc63b9d706
	if len(passphrase) < minLen || strings.TrimSpace(passphrase) == "" {
		return nil, ErrPassphraseShort
	}
	rec, err := age.NewScryptRecipient(passphrase)
	if err != nil {
		return nil, fmt.Errorf("connprofile: passphrase: %w", err)
	}
	if workFactor > 0 {
		rec.SetWorkFactor(workFactor)
	}
	plain, err := json.Marshal(p)
	if err != nil {
		return nil, fmt.Errorf("connprofile: encode sealed payload: %w", err)
	}
	var out bytes.Buffer
	aw := armor.NewWriter(&out)
	w, err := age.Encrypt(aw, rec)
	if err != nil {
		return nil, fmt.Errorf("connprofile: seal: %w", err)
	}
	if _, err := w.Write(plain); err != nil {
		return nil, fmt.Errorf("connprofile: seal: %w", err)
	}
	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("connprofile: seal: %w", err)
	}
	if err := aw.Close(); err != nil {
		return nil, fmt.Errorf("connprofile: seal: %w", err)
	}
	if maxBytes > 0 && out.Len() > maxBytes {
		return nil, ErrTooLarge
	}
	return out.Bytes(), nil
}

// Open decrypts a sealed bundle under the size cap. A wrong passphrase and a
// damaged file give the same error so the file reveals nothing.
func Open(passphrase string, data []byte, maxBytes int) (SealedPayload, error) {
	if maxBytes > 0 && len(data) > maxBytes {
		return SealedPayload{}, ErrTooLarge
	}
	id, err := age.NewScryptIdentity(passphrase)
	if err != nil {
		return SealedPayload{}, ErrSealedOpen
	}
	id.SetMaxWorkFactor(maxScryptWorkFactor)
	r, err := age.Decrypt(armor.NewReader(bytes.NewReader(data)), id)
	if err != nil {
		return SealedPayload{}, ErrSealedOpen
	}
	limit := int64(maxBytes)
	if limit <= 0 {
		limit = 1 << 20
	}
	plain, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil || int64(len(plain)) > limit {
		return SealedPayload{}, ErrSealedOpen
	}
	var p SealedPayload
	if err := json.Unmarshal(plain, &p); err != nil {
		return SealedPayload{}, ErrBadBundle
	}
	return p, nil
}
