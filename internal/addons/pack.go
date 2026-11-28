package addons

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
)

// ReadPack reads a downloaded pack body, enforcing the size and hash the signed
// index promises. It never reads more than PackSize+1 bytes.
func ReadPack(r io.Reader, e IndexEntry) ([]byte, error) {
	if e.PackSize < 1 || e.PackSize > hardMaxPackBytes {
		return nil, fmt.Errorf("%w: pack_size", ErrTooLarge)
	}
	data, err := io.ReadAll(io.LimitReader(r, e.PackSize+1))
	if err != nil {
		return nil, &StorageError{Op: "read pack", Err: err}
	}
	if int64(len(data)) != e.PackSize {
		return nil, fmt.Errorf("%w: pack size", ErrHash)
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != e.PackSHA256 {
		return nil, fmt.Errorf("%w: pack", ErrHash)
	}
	return data, nil
}
