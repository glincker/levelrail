package network

// This file: the last applied mesh config on local disk, so a restarted node
// rejoins the mesh without waiting for the control plane.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"time"

	"github.com/glincker/levelrail/internal/fsacl"
)

// ErrForeignState means the saved mesh config belongs to another node ID, for example after a re-enroll.
var ErrForeignState = errors.New("network: saved mesh config belongs to another node")

// savedConfig has no private key field on purpose: the key lives only in its own file.
type savedConfig struct {
	NodeID     string      `json:"node_id"`
	Address    string      `json:"address,omitempty"`
	ListenPort int         `json:"listen_port,omitempty"`
	Peers      []savedPeer `json:"peers"`
}

type savedPeer struct {
	NodeID     string   `json:"node_id"`
	PublicKey  string   `json:"public_key"`
	Endpoint   string   `json:"endpoint,omitempty"`
	AllowedIPs []string `json:"allowed_ips"`
	Keepalive  string   `json:"keepalive,omitempty"`
}

func encodeState(cfg DeviceConfig) ([]byte, error) {
	// ref: b9ca9308a246
	out := savedConfig{NodeID: cfg.NodeID, ListenPort: cfg.ListenPort, Peers: make([]savedPeer, 0, len(cfg.Peers))}
	if cfg.Address.IsValid() {
		out.Address = cfg.Address.String()
	}
	for _, p := range cfg.Peers {
		sp := savedPeer{NodeID: p.NodeID, PublicKey: p.PublicKey.String(), Endpoint: p.Endpoint}
		if p.PersistentKeepalive > 0 {
			sp.Keepalive = p.PersistentKeepalive.String()
		}
		for _, ip := range p.AllowedIPs {
			sp.AllowedIPs = append(sp.AllowedIPs, ip.String())
		}
		out.Peers = append(out.Peers, sp)
	}
	return json.MarshalIndent(out, "", "  ")
}

func decodeState(raw []byte) (DeviceConfig, error) {
	var in savedConfig
	if err := json.Unmarshal(raw, &in); err != nil {
		return DeviceConfig{}, err
	}
	if in.NodeID == "" {
		return DeviceConfig{}, errors.New("no node ID")
	}
	if in.ListenPort < 0 || in.ListenPort > 65535 {
		return DeviceConfig{}, fmt.Errorf("listen port %d is out of range", in.ListenPort)
	}
	cfg := DeviceConfig{NodeID: in.NodeID, ListenPort: in.ListenPort}
	var err error
	if in.Address != "" {
		if cfg.Address, err = netip.ParsePrefix(in.Address); err != nil {
			return DeviceConfig{}, fmt.Errorf("address: %w", err)
		}
	}
	for _, sp := range in.Peers {
		p, err := sp.peer()
		if err != nil {
			return DeviceConfig{}, fmt.Errorf("peer %q: %w", sp.NodeID, err)
		}
		cfg.Peers = append(cfg.Peers, p)
	}
	return cfg, nil
}

func (sp savedPeer) peer() (PeerConfig, error) {
	p := PeerConfig{NodeID: sp.NodeID}
	var err error
	if p.PublicKey, err = ParseKey(sp.PublicKey); err != nil {
		return PeerConfig{}, err
	}
	if p.PublicKey.IsZero() {
		return PeerConfig{}, ErrZeroKey
	}
	if p.Endpoint, err = ParseEndpoint(sp.Endpoint); err != nil {
		return PeerConfig{}, err
	}
	if sp.Keepalive != "" {
		if p.PersistentKeepalive, err = time.ParseDuration(sp.Keepalive); err != nil {
			return PeerConfig{}, err
		}
	}
	for _, raw := range sp.AllowedIPs {
		ip, err := netip.ParsePrefix(raw)
		if err != nil {
			return PeerConfig{}, err
		}
		p.AllowedIPs = append(p.AllowedIPs, ip)
	}
	return p, nil
}

// writeStateFile replaces path atomically, so a crash mid-write cannot leave half a config.
func writeStateFile(path string, raw []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("network: create directory for mesh state %q: %w", path, err)
	}
	f, err := os.CreateTemp(dir, filepath.Base(path)+".tmp-*") // created 0600
	if err != nil {
		return fmt.Errorf("network: save mesh state %q: %w", path, err)
	}
	tmp := f.Name()
	defer func() { _ = os.Remove(tmp) }() // no-op once renamed
	err = fsacl.Protect(tmp)
	if err == nil {
		_, err = f.Write(raw)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		return fmt.Errorf("network: save mesh state %q: %w", path, err)
	}
	return nil
}

// stateStore remembers what is on disk so the periodic re-apply of an unchanged config writes nothing.
type stateStore struct {
	path   string
	logger *slog.Logger
	saved  []byte
	failed bool
}

// WithStateFile saves each applied config to path, without the private key, for Restore to read after a restart.
func WithStateFile(path string, logger *slog.Logger) LocalSinkOption {
	if logger == nil {
		logger = slog.Default()
	}
	return func(s *LocalSink) { s.state = &stateStore{path: path, logger: logger} }
}

// save never fails the caller: the mesh is already up, only a later restart is affected.
// On failure the old file goes too, because it may still list a peer that was just removed.
func (st *stateStore) save(cfg DeviceConfig) {
	raw, err := encodeState(cfg)
	if err == nil {
		if bytes.Equal(raw, st.saved) {
			return
		}
		err = writeStateFile(st.path, raw)
	}
	if err != nil {
		st.saved = nil
		if rerr := os.Remove(st.path); rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
			err = errors.Join(err, rerr)
		}
		if !st.failed {
			st.logger.Warn("mesh config not saved, a restart will wait for the control plane",
				slog.String("node_id", cfg.NodeID), slog.String("error", err.Error()))
		}
		st.failed = true
		return
	}
	st.saved, st.failed = raw, false
}

// Restore applies the saved config, if any, and reports whether it did. Call it before the control plane
// session starts: any later push replaces it, and a push that already arrived is never overridden.
func (s *LocalSink) Restore(ctx context.Context) (bool, error) {
	if s.state == nil {
		return false, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lastCfg.NodeID != "" {
		return false, nil
	}

	raw, err := os.ReadFile(s.state.path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("network: read mesh state: %w", err)
	}
	cfg, err := decodeState(raw)
	if err != nil {
		return false, fmt.Errorf("network: parse mesh state %q: %w", s.state.path, err)
	}
	if cfg.NodeID != s.nodeID {
		return false, fmt.Errorf("%w: saved for %q, this is %q", ErrForeignState, cfg.NodeID, s.nodeID)
	}

	cfg.PrivateKey = s.privateKey
	if err := s.mesh.Apply(ctx, cfg); err != nil {
		return false, fmt.Errorf("network: apply saved mesh config: %w", err)
	}
	s.listenPort = cfg.ListenPort
	s.lastCfg = cfg
	s.state.saved = raw
	return true, nil
}
