package backup

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/peerbackup"
)

const ageHeader = "age-encryption.org/v1\n"

// ErrPeerNeedsEncryption refuses plaintext bound for another instance.
var ErrPeerNeedsEncryption = errors.New("backup: only encrypted objects can be stored on another server; set up the backup encryption key and turn on dump encryption")

// IsPeer reports whether the destination is another instance's backup space. The stored flag
// decides; the path check also covers a hand made target pointing at a peer.
func (d Destination) IsPeer() bool {
	// ref: f1fe33a6118b
	if !d.IsWebDAV() {
		return false
	}
	if d.Peer {
		return true
	}
	u, err := WebDAVBaseURL(d.Endpoint, d.Bucket)
	return err == nil && strings.Contains(u.Path+"/", peerbackup.Prefix)
}

// requireSealed returns r unchanged in content, or fails when it is not age encrypted.
func requireSealed(r io.Reader) (io.Reader, error) {
	head := make([]byte, len(ageHeader))
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, fmt.Errorf("backup: read object: %w", err)
	}
	if string(head[:n]) != ageHeader {
		return nil, ErrPeerNeedsEncryption
	}
	if s, ok := r.(io.ReadSeeker); ok {
		if _, err := s.Seek(0, io.SeekStart); err != nil {
			return nil, fmt.Errorf("backup: rewind object: %w", err)
		}
		return s, nil
	}
	return io.MultiReader(bytes.NewReader(head), r), nil
}
