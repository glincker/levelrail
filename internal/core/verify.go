package core

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/x509"
	_ "embed"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"os"
	"runtime"
	"strings"
	"sync"
)

// Verification errors carry no paths or key material so they are safe to log.
var (
	ErrNoKey        = errors.New("no usable verification key")
	ErrUnreadable   = errors.New("engine binary unreadable")
	ErrNoSignature  = errors.New("engine signature missing")
	ErrBadSignature = errors.New("engine signature invalid")
	ErrWritable     = errors.New("engine binary is writable by others")
)

//go:embed engine_key.txt
var embeddedKeyPEM []byte

var (
	keyOnce sync.Once
	keyVal  *ecdsa.PublicKey
)

// EmbeddedKey returns the compiled-in public key, or nil when the file holds none.
func EmbeddedKey() *ecdsa.PublicKey {
	// ref: a79102a00d5c
	keyOnce.Do(func() { keyVal, _ = ParsePublicKey(embeddedKeyPEM) })
	return keyVal
}

// ParsePublicKey reads a PEM encoded P-256 public key.
func ParsePublicKey(b []byte) (*ecdsa.PublicKey, error) {
	blk, _ := pem.Decode(b)
	if blk == nil {
		return nil, ErrNoKey
	}
	pub, err := x509.ParsePKIXPublicKey(blk.Bytes)
	if err != nil {
		return nil, ErrNoKey
	}
	k, ok := pub.(*ecdsa.PublicKey)
	if !ok || k.Curve != elliptic.P256() {
		return nil, ErrNoKey
	}
	return k, nil
}

// ReadVerified reads the binary once and checks the detached signature "<path>.sig" over its
// SHA-256. It returns the verified bytes so the caller runs exactly what was checked.
func ReadVerified(path string, key *ecdsa.PublicKey) ([]byte, error) {
	if key == nil {
		return nil, ErrNoKey
	}
	info, err := os.Stat(path) //nolint:gosec // local path chosen by the operator or test
	if err != nil || !info.Mode().IsRegular() {
		return nil, ErrUnreadable
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o022 != 0 {
		return nil, ErrWritable
	}
	data, err := os.ReadFile(path) //nolint:gosec // local path chosen by the operator or test
	if err != nil {
		return nil, ErrUnreadable
	}
	raw, err := os.ReadFile(path + ".sig") //nolint:gosec // local path chosen by the operator or test
	if err != nil {
		return nil, ErrNoSignature
	}
	sig := decodeSignature(raw)
	sum := sha256.Sum256(data)
	if !ecdsa.VerifyASN1(key, sum[:], sig) {
		return nil, ErrBadSignature
	}
	return data, nil
}

// decodeSignature accepts the base64 text form written by sign-blob or raw DER bytes.
func decodeSignature(raw []byte) []byte {
	if b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw))); err == nil {
		return b
	}
	return raw
}
