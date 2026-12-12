package backup

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/peerbackup"
	"github.com/glincker/levelrail/internal/store"
)

func TestPeerDestinationGetsNoPlaintextManifest(t *testing.T) {
	peer := Destination{Endpoint: WebDAVEndpointScheme + "https://203.0.113.10" + peerbackup.Prefix[:len(peerbackup.Prefix)-1], Bucket: "backups"}
	if !peer.IsPeer() {
		t.Fatal("peer destination not recognised")
	}
	if (Destination{Endpoint: WebDAVEndpointScheme + "https://dav.example.com/files", Bucket: "backups"}).IsPeer() {
		t.Fatal("ordinary webdav target treated as a peer")
	}
	// A nil uploader would panic if a manifest were written.
	if err := (&CopyRunner{}).writeManifest(context.Background(), peer, store.BackupCopy{}, store.BackupHistory{}, "sum"); err != nil {
		t.Fatal(err)
	}
}

func TestPeerFlagDecidesRegardlessOfPath(t *testing.T) {
	hidden := Destination{Peer: true, Endpoint: WebDAVEndpointScheme + "https://203.0.113.10/#" + peerbackup.Prefix, Bucket: "backups"}
	if !hidden.IsPeer() {
		t.Fatal("flagged target not treated as a peer")
	}
	err := (Routed{}).Upload(context.Background(), hidden, "db/x", strings.NewReader("plain"), 5)
	if !errors.Is(err, ErrPeerNeedsEncryption) {
		t.Fatalf("plaintext upload err = %v", err)
	}
	plain := Destination{Peer: true, Endpoint: WebDAVEndpointScheme + "http://203.0.113.10", Bucket: "backups"}
	setWebDAVPrivate(t, true)
	if _, err := newWebDAV(plain); !errors.Is(err, ErrWebDAVBadEndpoint) {
		t.Fatalf("http peer err = %v", err)
	}
}
