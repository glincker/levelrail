package providerpool

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
	"sync"

	"golang.org/x/crypto/ssh"
)

// KeyStore keeps the private half of the adoption key; the implementation seals it.
type KeyStore interface {
	LoadKey(ctx context.Context) (pemText string, found bool, err error)
	SaveKey(ctx context.Context, pemText string) error
}

// Keyring holds the one SSH keypair of this install, minted on first use.
type Keyring struct {
	store   KeyStore
	comment string
	mu      sync.Mutex
}

// NewKeyring returns a keyring over store; comment labels the public key at the machine.
func NewKeyring(store KeyStore, comment string) *Keyring {
	// ref: e684345057a0
	return &Keyring{store: store, comment: comment}
}

// ErrNoKeyStore is returned when the install has no sealed storage for the key.
var ErrNoKeyStore = errors.New("providerpool: no secret storage is configured for the adoption key")

func (k *Keyring) load(ctx context.Context) (string, error) {
	if k == nil || k.store == nil {
		return "", ErrNoKeyStore
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	pemText, ok, err := k.store.LoadKey(ctx)
	if err != nil {
		return "", fmt.Errorf("providerpool: load adoption key: %w", err)
	}
	if ok && pemText != "" {
		return pemText, nil
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", fmt.Errorf("providerpool: mint adoption key: %w", err)
	}
	block, err := ssh.MarshalPrivateKey(priv, k.comment)
	if err != nil {
		return "", fmt.Errorf("providerpool: encode adoption key: %w", err)
	}
	pemText = string(pem.EncodeToMemory(block))
	if err := k.store.SaveKey(ctx, pemText); err != nil {
		return "", fmt.Errorf("providerpool: store adoption key: %w", err)
	}
	return pemText, nil
}

// PublicKey returns the authorized_keys line, minting the pair once when none exists.
func (k *Keyring) PublicKey(ctx context.Context) (string, error) {
	pemText, err := k.load(ctx)
	if err != nil {
		return "", err
	}
	signer, err := ssh.ParsePrivateKey([]byte(pemText))
	if err != nil {
		return "", errors.New("providerpool: the stored adoption key is unreadable")
	}
	line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey())))
	if k.comment != "" {
		line += " " + k.comment
	}
	return line, nil
}

// PrivateKey returns the PEM for in-process use only; no route may return it.
func (k *Keyring) PrivateKey(ctx context.Context) (string, error) {
	return k.load(ctx)
}
