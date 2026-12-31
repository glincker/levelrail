// Package termrec records the output of terminal sessions, masked and encrypted.
package termrec

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/glincker/levelrail/internal/secrets"
)

const bindingScope = "terminal_recording"

// ErrNoKey means no master key is loaded, so nothing can be recorded or replayed.
var ErrNoKey = secrets.ErrNoMasterKey

// Keys gives each recording its own data key; *secrets.Manager satisfies it.
type Keys interface {
	NewDataKey(save func(wrapped []byte) error) ([]byte, error)
	OpenDataKey(wrapped []byte) ([]byte, error)
}

// binding ties a chunk to its recording and position, so swapped rows do not decrypt.
func binding(id string, seq int) secrets.Binding {
	return secrets.Binding{Scope: bindingScope, Owner: id, Key: strconv.Itoa(seq)}
}

func seal(key []byte, id string, seq int, plain string) ([]byte, error) {
	out, err := secrets.EncryptValue(key, binding(id, seq), plain)
	if err != nil {
		return nil, fmt.Errorf("termrec: seal chunk: %w", err)
	}
	return out, nil
}

func open(key []byte, id string, seq int, sealed []byte) (string, error) {
	plain, legacy, err := secrets.DecryptValue(key, binding(id, seq), sealed)
	if err != nil {
		return "", fmt.Errorf("termrec: open chunk: %w", err)
	}
	if legacy {
		return "", errors.New("termrec: open chunk: unbound ciphertext")
	}
	return plain, nil
}
