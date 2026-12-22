// Package sharemount turns an app's attached network shares into volumes
// mounted on the node the app runs on.
package sharemount

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

const volumeNamePrefix = "lr-share-"

// Store is what the service reads and where it records mount outcomes.
type Store interface {
	ListAppShareMounts(ctx context.Context, serviceName string) ([]store.AppShareMount, error)
	GetNetworkShare(ctx context.Context, id string) (store.NetworkShare, error)
	SetAppShareMountStatus(ctx context.Context, serviceName, name, status, message, checkedAt string) error
}

// Secrets resolves a share password.
type Secrets interface {
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
}

// Service mounts shares for apps.
type Service struct {
	store   Store
	secrets Secrets
	now     func() time.Time
}

// New builds a Service. secrets may be nil, which only NFS shares work with.
func New(st Store, secrets Secrets) *Service {
	// ref: d2a0e9d3aa71
	return &Service{store: st, secrets: secrets, now: time.Now}
}

// EnsureAll mounts every share attached to serviceName on rt's node and
// returns the container mounts. It stops at the first share that fails.
func (s *Service) EnsureAll(ctx context.Context, rt docker.Runtime, serviceName string) ([]docker.VolumeMount, error) {
	mounts, err := s.store.ListAppShareMounts(ctx, serviceName)
	if err != nil {
		return nil, fmt.Errorf("sharemount: %w", err)
	}
	out := make([]docker.VolumeMount, 0, len(mounts))
	for _, m := range mounts {
		vm, err := s.Ensure(ctx, rt, m)
		if err != nil {
			return nil, err
		}
		out = append(out, vm)
	}
	return out, nil
}

// Ensure mounts one share on rt's node and records the outcome.
func (s *Service) Ensure(ctx context.Context, rt docker.Runtime, m store.AppShareMount) (docker.VolumeMount, error) {
	vm, err := s.ensure(ctx, rt, m)
	status, message := store.ShareMountReady, ""
	if err != nil {
		status, message = store.ShareMountError, err.Error()
	}
	if serr := s.store.SetAppShareMountStatus(ctx, m.ServiceName, m.Name, status, message, s.now().UTC().Format(time.RFC3339)); serr != nil && err == nil {
		err = serr
	}
	if err != nil {
		return docker.VolumeMount{}, fmt.Errorf("sharemount: mount %q: %w", m.Name, err)
	}
	return vm, nil
}

func (s *Service) ensure(ctx context.Context, rt docker.Runtime, m store.AppShareMount) (docker.VolumeMount, error) {
	var none docker.VolumeMount
	ensurer, ok := rt.(docker.ShareVolumeEnsurer)
	if !ok {
		return none, errors.New("this node cannot mount network shares")
	}
	share, err := s.store.GetNetworkShare(ctx, m.ShareID)
	if err != nil {
		return none, err
	}
	remote := share.RemotePath
	if m.Subpath != "" {
		remote = path.Join(remote, m.Subpath)
	}
	opts, password, err := s.driverOpts(ctx, share, remote)
	if err != nil {
		return none, err
	}
	if m.ReadOnly {
		opts["o"] += ",ro"
	}
	name := VolumeName(share, m)
	err = ensurer.EnsureShareVolume(ctx, docker.ShareVolume{Name: name, DriverOpts: opts, Address: Address(share)})
	if err != nil {
		return none, errors.New(Explain(share.Protocol, share.Host, scrub(err.Error(), password)))
	}
	return docker.VolumeMount{Name: name, ContainerPath: m.ContainerPath, ReadOnly: m.ReadOnly, NoCopy: true}, nil
}

// driverOpts builds the mount options for remote on share, and returns the
// password so the caller can scrub it from errors.
func (s *Service) driverOpts(ctx context.Context, share store.NetworkShare, remote string) (map[string]string, string, error) {
	password := ""
	if share.Protocol == store.NetworkShareProtocolCIFS {
		if s.secrets == nil {
			return nil, "", errors.New("no master key is configured, the share password cannot be read")
		}
		var err error
		if password, err = s.secrets.Resolve(ctx, store.NetworkShareSecretsKey(share.ID), "password"); err != nil {
			return nil, "", fmt.Errorf("read the password of share %q: %w", share.Name, err)
		}
	}
	opts, err := docker.NetworkShareDriverOpts(docker.NetworkShareVolumeOpts{
		Protocol: share.Protocol, Host: share.Host, RemotePath: remote,
		MountOptions: share.MountOptions, Username: share.Username, Password: password,
	})
	return opts, password, err
}

// VolumeName is stable for one share revision, subpath and mode, so an edit
// gets a new Docker volume. The password is deliberately not part of it.
func VolumeName(share store.NetworkShare, m store.AppShareMount) string {
	sum := sha256.Sum256([]byte(share.ID + "|" + strconv.FormatInt(share.Revision, 10) + "|" + m.Subpath + "|" + strconv.FormatBool(m.ReadOnly)))
	return volumeNamePrefix + hex.EncodeToString(sum[:8])
}

// Address is the NAS host:port to dial, honoring a port= mount option.
func Address(share store.NetworkShare) string {
	port := "2049"
	if share.Protocol == store.NetworkShareProtocolCIFS {
		port = "445"
	}
	for _, opt := range strings.Split(share.MountOptions, ",") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(opt), "port="); ok && v != "" {
			port = v
		}
	}
	return net.JoinHostPort(share.Host, port)
}

func scrub(message, password string) string {
	if password != "" {
		message = strings.ReplaceAll(message, strings.ReplaceAll(password, ",", ",,"), "***")
		message = strings.ReplaceAll(message, password, "***")
	}
	return docker.RedactMountSecrets(message)
}
