package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// AgentEndpointScheme marks a destination whose bytes live in an enrolled node's confined storage directory instead of an S3 bucket.
const AgentEndpointScheme = store.AgentEndpointScheme

// AgentEndpoint returns the destination endpoint that points at nodeID.
func AgentEndpoint(nodeID string) string { return AgentEndpointScheme + nodeID }

// NodeFiles is the control plane view of a node's confined storage directory, reached over the existing agent session.
type NodeFiles interface {
	Put(ctx context.Context, nodeID, path string, r io.Reader) error
	Get(ctx context.Context, nodeID, path string) (io.ReadCloser, error)
	Delete(ctx context.Context, nodeID, path string) error
	List(ctx context.Context, nodeID, prefix string) ([]RemoteObject, error)
}

// ErrNodeFilesUnavailable is returned when an agent destination is used but no node transport is wired.
var ErrNodeFilesUnavailable = errors.New("backup: agent node destinations are not available on this control plane")

// ErrAgentDestinationUnsupported is returned by flows that only speak S3 (WAL shipping, base backups, point in time restore).
var ErrAgentDestinationUnsupported = errors.New("backup: this feature needs an S3 compatible destination, not an agent node directory")

func (d Destination) agentNode() (string, bool) {
	if !strings.HasPrefix(d.Endpoint, AgentEndpointScheme) {
		return "", false
	}
	return strings.TrimPrefix(d.Endpoint, AgentEndpointScheme), true
}

// IsAgent reports whether d is an agent node directory destination.
func (d Destination) IsAgent() bool {
	_, ok := d.agentNode()
	return ok
}

func (d Destination) agentPath(key string) string {
	return path.Join(d.Bucket, key)
}

// Routed sends operations for an agent destination to the node and everything else to the S3 implementations.
type Routed struct {
	Files NodeFiles
	// LocalRoot confines local:// targets; empty disables them.
	LocalRoot string
	// LocalRootFn, when set, is read per operation and wins over LocalRoot.
	LocalRootFn func() string
	// Restic serves snapshot keys; the other fields serve stored objects.
	Restic *Restic
}

func (r Routed) files(d Destination) (NodeFiles, string, error) {
	node, _ := d.agentNode()
	if r.Files == nil {
		return nil, "", ErrNodeFilesUnavailable
	}
	return r.Files, node, nil
}

// Upload implements Uploader.
func (r Routed) Upload(ctx context.Context, dest Destination, key string, rd io.Reader, size int64) error {
	if IsResticKey(key) {
		return errors.New("backup: a snapshot cannot be written as a stored object")
	}
	if dest.IsShare() {
		return r.shareUpload(ctx, dest, key, rd)
	}
	if dest.IsLocal() {
		return r.localUpload(dest, key, rd)
	}
	if dest.IsWebDAV() {
		w, err := newWebDAV(dest)
		if err != nil {
			return err
		}
		return w.Upload(ctx, key, rd)
	}
	if dest.IsAzure() {
		a, err := newAzureBlob(dest)
		if err != nil {
			return err
		}
		return a.Upload(ctx, key, rd)
	}
	if dest.IsCloudDrive() {
		d, err := newCloudDrive(dest)
		if err != nil {
			return err
		}
		return d.upload(ctx, key, rd)
	}
	if dest.IsSFTP() {
		c, err := newSFTP(dest)
		if err != nil {
			return err
		}
		return c.Upload(ctx, key, rd)
	}
	if !dest.IsAgent() {
		return S3Uploader{}.Upload(ctx, dest, key, rd, size)
	}
	f, node, err := r.files(dest)
	if err != nil {
		return err
	}
	if err := f.Put(ctx, node, dest.agentPath(key), rd); err != nil {
		return fmt.Errorf("backup: upload to node %q: %w", node, err)
	}
	return nil
}

// Download implements Downloader.
func (r Routed) Download(ctx context.Context, dest Destination, key string) (io.ReadCloser, error) {
	if IsResticKey(key) {
		if r.Restic == nil {
			return nil, errResticUnavailable
		}
		return r.Restic.Dump(ctx, dest, key)
	}
	if dest.IsShare() {
		return r.shareDownload(ctx, dest, key)
	}
	if dest.IsLocal() {
		return r.localDownload(dest, key)
	}
	if dest.IsWebDAV() {
		w, err := newWebDAV(dest)
		if err != nil {
			return nil, err
		}
		return w.Download(ctx, key, 0)
	}
	if dest.IsAzure() {
		a, err := newAzureBlob(dest)
		if err != nil {
			return nil, err
		}
		return a.Download(ctx, key, 0)
	}
	if dest.IsCloudDrive() {
		d, err := newCloudDrive(dest)
		if err != nil {
			return nil, err
		}
		return d.download(ctx, key)
	}
	if dest.IsSFTP() {
		c, err := newSFTP(dest)
		if err != nil {
			return nil, err
		}
		return c.Download(ctx, key)
	}
	if !dest.IsAgent() {
		return S3Downloader{}.Download(ctx, dest, key)
	}
	f, node, err := r.files(dest)
	if err != nil {
		return nil, err
	}
	rc, err := f.Get(ctx, node, dest.agentPath(key))
	if err != nil {
		return nil, fmt.Errorf("backup: download from node %q: %w", node, err)
	}
	return rc, nil
}

// Delete implements Deleter.
func (r Routed) Delete(ctx context.Context, dest Destination, key string) error {
	if IsResticKey(key) {
		if r.Restic == nil {
			return errResticUnavailable
		}
		return r.Restic.Forget(ctx, dest, key)
	}
	if dest.IsShare() {
		return r.shareDelete(ctx, dest, key)
	}
	if dest.IsLocal() {
		return r.localDelete(dest, key)
	}
	if dest.IsWebDAV() {
		w, err := newWebDAV(dest)
		if err != nil {
			return err
		}
		return w.Delete(ctx, key)
	}
	if dest.IsAzure() {
		a, err := newAzureBlob(dest)
		if err != nil {
			return err
		}
		return a.Delete(ctx, key)
	}
	if dest.IsCloudDrive() {
		d, err := newCloudDrive(dest)
		if err != nil {
			return err
		}
		return d.remove(ctx, key)
	}
	if dest.IsSFTP() {
		c, err := newSFTP(dest)
		if err != nil {
			return err
		}
		return c.Delete(ctx, key)
	}
	if !dest.IsAgent() {
		return S3Deleter{}.Delete(ctx, dest, key)
	}
	f, node, err := r.files(dest)
	if err != nil {
		return err
	}
	if err := f.Delete(ctx, node, dest.agentPath(key)); err != nil {
		return fmt.Errorf("backup: delete on node %q: %w", node, err)
	}
	return nil
}

// List implements Lister; keys come back relative to the destination directory, like S3 keys.
func (r Routed) List(ctx context.Context, dest Destination, prefix string) ([]RemoteObject, error) {
	if dest.IsShare() {
		return r.shareList(ctx, dest, prefix)
	}
	if dest.IsLocal() {
		return r.localList(dest, prefix)
	}
	if dest.IsWebDAV() {
		w, err := newWebDAV(dest)
		if err != nil {
			return nil, err
		}
		return w.List(ctx, prefix)
	}
	if dest.IsAzure() {
		a, err := newAzureBlob(dest)
		if err != nil {
			return nil, err
		}
		return a.List(ctx, prefix)
	}
	if dest.IsCloudDrive() {
		d, err := newCloudDrive(dest)
		if err != nil {
			return nil, err
		}
		return d.list(ctx, prefix)
	}
	if dest.IsSFTP() {
		c, err := newSFTP(dest)
		if err != nil {
			return nil, err
		}
		return c.List(ctx, prefix)
	}
	if !dest.IsAgent() {
		return S3Lister{}.List(ctx, dest, prefix)
	}
	f, node, err := r.files(dest)
	if err != nil {
		return nil, err
	}
	base := dest.agentPath("") + "/"
	objs, err := f.List(ctx, node, base+prefix)
	if err != nil {
		return nil, fmt.Errorf("backup: list on node %q: %w", node, err)
	}
	for i := range objs {
		objs[i].Key = strings.TrimPrefix(objs[i].Key, base)
	}
	return objs, nil
}

// Head implements ObjectProber for every destination kind, so drills are not limited to S3.
func (r Routed) Head(ctx context.Context, dest Destination, key string) (ObjectInfo, error) {
	if IsResticKey(key) {
		if r.Restic == nil {
			return ObjectInfo{}, errResticUnavailable
		}
		ok, err := r.Restic.Exists(ctx, dest, key)
		return ObjectInfo{Exists: ok}, err
	}
	if isPlainS3(dest) {
		return S3Prober{}.Head(ctx, dest, key)
	}
	objs, err := r.List(ctx, dest, key)
	if err != nil {
		return ObjectInfo{}, fmt.Errorf("backup: head %q: %w", key, err)
	}
	for _, o := range objs {
		if o.Key == key {
			return ObjectInfo{Exists: true, Size: o.Size}, nil
		}
	}
	return ObjectInfo{}, nil
}

// Test implements Tester with a write, read back and delete of a tiny object.
func (r Routed) Test(ctx context.Context, dest Destination) error {
	if dest.IsShare() {
		_, err := r.shareProbe(ctx, dest)
		return err
	}
	if dest.IsLocal() {
		return r.localTest(ctx, dest)
	}
	if dest.IsWebDAV() || dest.IsSFTP() || dest.IsAzure() || dest.IsCloudDrive() {
		_, err := r.Probe(ctx, dest)
		return err
	}
	if !dest.IsAgent() {
		return S3Tester{}.Test(ctx, dest)
	}
	f, node, err := r.files(dest)
	if err != nil {
		return err
	}
	suffix, err := randomSuffix()
	if err != nil {
		return err
	}
	probe := dest.agentPath(".probe-" + node + "-" + suffix)
	remove, cleanup := probeRemover(ctx, func(ctx context.Context) error { return f.Delete(ctx, node, probe) })
	defer cleanup()
	if err := f.Put(ctx, node, probe, strings.NewReader("ok")); err != nil {
		return fmt.Errorf("backup: test node %q: %w", node, err)
	}
	rc, err := f.Get(ctx, node, probe)
	if err != nil {
		return fmt.Errorf("backup: test node %q: %w", node, err)
	}
	got, readErr := io.ReadAll(rc)
	_ = rc.Close()
	if readErr != nil || string(got) != "ok" {
		return fmt.Errorf("backup: test node %q: object read back did not match what was written", node)
	}
	if err := remove(); err != nil {
		return fmt.Errorf("backup: test node %q: %w", node, err)
	}
	return nil
}

func isPlainS3(d Destination) bool {
	return !d.IsShare() && !d.IsLocal() && !d.IsWebDAV() && !d.IsSFTP() && !d.IsAzure() && !d.IsCloudDrive() && !d.IsAgent()
}

// Check implements ReadChecker: it reaches and reads the destination and never writes to it.
func (r Routed) Check(ctx context.Context, dest Destination) error {
	switch {
	case dest.IsShare():
		return r.shareCheck(ctx, dest)
	case dest.IsLocal():
		return r.localCheck(ctx, dest)
	case dest.IsWebDAV():
		w, err := newWebDAV(dest)
		if err != nil {
			return err
		}
		_, err = w.propfind(ctx, "")
		return err
	case dest.IsAzure():
		a, err := newAzureBlob(dest)
		if err != nil {
			return err
		}
		_, err = a.listPage(ctx, url.Values{"restype": {"container"}, "comp": {"list"}, "maxresults": {"1"}})
		return err
	case dest.IsSFTP():
		c, err := newSFTP(dest)
		if err != nil {
			return err
		}
		return c.check(ctx)
	case dest.IsCloudDrive(), dest.IsAgent():
		_, err := r.List(ctx, dest, "")
		return err
	default:
		return S3Tester{}.Test(ctx, dest)
	}
}

// Probe implements Prober; a local folder also reports free space, other kinds only latency.
func (r Routed) Probe(ctx context.Context, dest Destination) (TestReport, error) {
	if dest.IsShare() {
		return r.shareProbe(ctx, dest)
	}
	if dest.IsWebDAV() {
		w, err := newWebDAV(dest)
		if err != nil {
			return TestReport{}, err
		}
		return w.Probe(ctx)
	}
	if dest.IsAzure() {
		a, err := newAzureBlob(dest)
		if err != nil {
			return TestReport{}, err
		}
		return a.Probe(ctx)
	}
	if dest.IsCloudDrive() {
		return probeCloud(ctx, dest)
	}
	if dest.IsSFTP() {
		c, err := newSFTP(dest)
		if err != nil {
			return TestReport{}, err
		}
		return c.Probe(ctx)
	}
	start := time.Now()
	if err := r.Test(ctx, dest); err != nil {
		return TestReport{}, err
	}
	rep := TestReport{OK: true, LatencyMs: time.Since(start).Milliseconds()}
	if dest.IsLocal() {
		if dir, err := r.localPath(dest, ""); err == nil {
			if free, ok := freeBytes(dir); ok && free <= math.MaxInt64 {
				n := int64(free)
				rep.FreeBytes = &n
			}
		}
	}
	return rep, nil
}
