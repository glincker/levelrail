package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/keyfile"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

const agentCAKeyEnvKey = "key"

// agentCAKeyService lives in the reserved control plane namespace, which no app name can reach.
var agentCAKeyService = secrets.ControlPlaneService("agent-ca")

const agentCALockFilename = "agent-ca.lock"

// defaultAgentCALockWait bounds the boot wait on a peer holding the CA lock; CA creation takes
// well under a second, so minutes means a second server on the same data dir (APP_AGENT_CA_LOCK_WAIT).
const defaultAgentCALockWait = 2 * time.Minute

// agentCAStore is the slice of the store the CA load needs when deciding whether a partial CA can be rebuilt.
type agentCAStore interface {
	GetServiceDEK(ctx context.Context, serviceName string) ([]byte, error)
	ListNodes(ctx context.Context) ([]store.Node, error)
}

// openSecretsManager runs before the agent CA load so the CA key can be sealed.
// Non-fatal, like bootstrapAdmin: secrets-dependent routes fail specifically instead of refusing startup.
func (s *bootState) openSecretsManager(dataDir string) {
	mgr, keyPath, err := loadSecretsManager(s.db, dataDir, secretsManagerOptions(s.logger)...)
	if err != nil {
		s.logger.Warn("secrets not configured", slog.String("error", err.Error()))
	}
	s.secretsManager, s.masterKeyFilePath = mgr, keyPath
}

type agentCAFiles struct {
	certPath, keyPath   string
	certPEM, plainKey   []byte
	haveCert, havePlain bool
}

// A regenerated CA would invalidate every enrolled agent's certificate, so a new one is
// made only when no key exists anywhere, or a half-written CA was never used to enroll a node.
func loadOrGenerateAgentCA(ctx context.Context, logger *slog.Logger, dataDir string, sm *secrets.Manager, st agentCAStore) (*agent.CA, error) {
	if err := os.MkdirAll(dataDir, 0o750); err != nil { //nolint:gosec // operator-controlled startup config, not user input
		return nil, err
	}
	unlock, err := lockAgentCA(ctx, logger, filepath.Join(dataDir, agentCALockFilename),
		envDurationOrDefault(logger, "APP_AGENT_CA_LOCK_WAIT", defaultAgentCALockWait))
	if err != nil {
		return nil, err
	}
	defer unlock()

	f := agentCAFiles{certPath: filepath.Join(dataDir, agentCACertFilename), keyPath: filepath.Join(dataDir, agentCAKeyFilename)}
	if f.certPEM, f.haveCert, err = readOptionalFile(f.certPath); err != nil {
		return nil, fmt.Errorf("read agent CA certificate: %w", err)
	}
	if f.plainKey, f.havePlain, err = readOptionalFile(f.keyPath); err != nil {
		return nil, fmt.Errorf("read agent CA private key: %w", err)
	}
	if sm == nil {
		return loadPlainAgentCA(ctx, st, f)
	}

	sealed, err := sm.Resolve(ctx, agentCAKeyService, agentCAKeyEnvKey)
	switch {
	case err == nil:
		if f.havePlain && !bytes.Equal(f.plainKey, []byte(sealed)) {
			return nil, fmt.Errorf("agent CA key file %s differs from the stored key: restore the matching pair", f.keyPath)
		}
		if !f.haveCert {
			return recoverAgentCA(ctx, st, sm, f, "agent CA key is stored but certificate "+f.certPath+" is missing")
		}
		if f.havePlain {
			logger.Info("the plain agent CA key file is no longer used and can be removed", slog.String("path", f.keyPath))
		}
		return agent.LoadCA(f.certPEM, []byte(sealed))
	case !errors.Is(err, secrets.ErrValueNotFound):
		return nil, fmt.Errorf("read sealed agent CA key: %w", err)
	}

	if f.havePlain {
		if !f.haveCert {
			return recoverAgentCA(ctx, st, sm, f, "agent CA key file exists but certificate "+f.certPath+" is missing")
		}
		ca, err := agent.LoadCA(f.certPEM, f.plainKey)
		if err != nil {
			return nil, err
		}
		if err := sealAgentCAKey(ctx, sm, f.plainKey); err != nil {
			return nil, err
		}
		logger.Info("agent CA key is now stored sealed; the plain key file can be removed", slog.String("path", f.keyPath))
		return ca, nil
	}
	if f.haveCert {
		return recoverAgentCA(ctx, st, sm, f, "agent CA certificate "+f.certPath+" exists but its key is missing")
	}
	return generateAgentCA(ctx, sm, f)
}

// recoverAgentCA rebuilds a half-written CA only while no node holds a certificate from it.
func recoverAgentCA(ctx context.Context, st agentCAStore, sm *secrets.Manager, f agentCAFiles, problem string) (*agent.CA, error) {
	enrolled, err := anyNodeEnrolled(ctx, st)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", problem, err)
	}
	if enrolled {
		return nil, fmt.Errorf("%s and nodes are enrolled under it: restore the CA files from the escrow bundle", problem)
	}
	if err := keepReplacedSealedKey(ctx, sm, time.Now()); err != nil {
		return nil, err
	}
	return generateAgentCA(ctx, sm, f)
}

// keepReplacedSealedKey copies a sealed key that a rebuild is about to overwrite into a
// timestamped sealed slot, so a wrong recovery can still be undone from the old key.
func keepReplacedSealedKey(ctx context.Context, sm *secrets.Manager, now time.Time) error {
	if sm == nil {
		return nil
	}
	old, err := sm.Resolve(ctx, agentCAKeyService, agentCAKeyEnvKey)
	if errors.Is(err, secrets.ErrValueNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read sealed agent CA key before replacing it: %w", err)
	}
	slot := agentCAKeyEnvKey + "_replaced_" + now.UTC().Format("20060102T150405.000000000Z")
	if err := sm.SetValue(ctx, agentCAKeyService, slot, old); err != nil {
		return fmt.Errorf("keep replaced sealed agent CA key: %w", err)
	}
	return nil
}

// replacedKeyPath never reuses an existing .replaced file, so an earlier set aside key or certificate survives.
func replacedKeyPath(keyPath string, now time.Time) string {
	p := keyPath + ".replaced"
	if _, err := os.Stat(p); errors.Is(err, os.ErrNotExist) {
		return p
	}
	return p + "-" + now.UTC().Format("20060102T150405.000000000Z")
}

func anyNodeEnrolled(ctx context.Context, st agentCAStore) (bool, error) {
	if st == nil {
		return true, nil
	}
	nodes, err := st.ListNodes(ctx)
	if err != nil {
		return false, fmt.Errorf("list nodes: %w", err)
	}
	for _, n := range nodes {
		if n.CertFingerprint != "" {
			return true, nil
		}
	}
	return false, nil
}

// generateAgentCA sets an old plain key aside, then stores the new key, then the certificate:
// a crash at any step leaves no mismatched pair, only a state recoverAgentCA can rebuild.
func generateAgentCA(ctx context.Context, sm *secrets.Manager, f agentCAFiles) (*agent.CA, error) {
	ca, err := agent.GenerateCA()
	if err != nil {
		return nil, fmt.Errorf("generate agent CA: %w", err)
	}
	// Never delete a replaced key; it stays beside the new one for a manual restore.
	if f.havePlain {
		if err := keyfile.Rename(f.keyPath, replacedKeyPath(f.keyPath, time.Now())); err != nil {
			return nil, fmt.Errorf("set aside replaced agent CA key file: %w", err)
		}
	}
	if sm == nil {
		if err := keyfile.Write(f.certPath, ca.CertPEM()); err != nil {
			return nil, fmt.Errorf("persist agent CA certificate: %w", err)
		}
		if err := keyfile.Write(f.keyPath, ca.KeyPEM()); err != nil {
			return nil, fmt.Errorf("persist agent CA private key: %w", err)
		}
		return ca, nil
	}
	// An old certificate beside a newly stored key would be a pair no boot can load.
	if f.haveCert {
		if err := keyfile.Rename(f.certPath, replacedKeyPath(f.certPath, time.Now())); err != nil {
			return nil, fmt.Errorf("set aside replaced agent CA certificate: %w", err)
		}
	}
	if err := sealAgentCAKey(ctx, sm, ca.KeyPEM()); err != nil {
		return nil, err
	}
	if err := keyfile.Write(f.certPath, ca.CertPEM()); err != nil {
		return nil, fmt.Errorf("persist agent CA certificate: %w", err)
	}
	return ca, nil
}

// sealAgentCAKey stores the key and reads it back, so a plain file is only ever superseded by a verified copy.
func sealAgentCAKey(ctx context.Context, sm *secrets.Manager, keyPEM []byte) error {
	if err := sm.SetValue(ctx, agentCAKeyService, agentCAKeyEnvKey, string(keyPEM)); err != nil {
		return fmt.Errorf("store sealed agent CA key: %w", err)
	}
	got, err := sm.Resolve(ctx, agentCAKeyService, agentCAKeyEnvKey)
	if err != nil {
		return fmt.Errorf("verify sealed agent CA key: %w", err)
	}
	if got != string(keyPEM) {
		return errors.New("verify sealed agent CA key: read back differs from the stored key")
	}
	return nil
}

// loadPlainAgentCA is the no-master-key fallback. A sealed copy that cannot be opened
// must stop boot: a fresh plain CA would silently orphan every enrolled agent.
func loadPlainAgentCA(ctx context.Context, st agentCAStore, f agentCAFiles) (*agent.CA, error) {
	if f.haveCert && f.havePlain {
		return agent.LoadCA(f.certPEM, f.plainKey)
	}
	if st != nil {
		_, err := st.GetServiceDEK(ctx, agentCAKeyService)
		if err == nil {
			return nil, errors.New("agent CA key is stored sealed but the master key did not load")
		}
		if !errors.Is(err, store.ErrServiceDEKNotFound) {
			return nil, fmt.Errorf("check for sealed agent CA key: %w", err)
		}
	}
	if f.haveCert || f.havePlain {
		return recoverAgentCA(ctx, st, nil, f, "agent CA is incomplete: need both "+f.certPath+" and "+f.keyPath)
	}
	return generateAgentCA(ctx, nil, f)
}

// readAgentCAKey returns the stored CA key for the escrow bundle, falling back to a kept plain file.
func readAgentCAKey(ctx context.Context, sm *secrets.Manager, dataDir string) ([]byte, error) {
	if sm != nil {
		v, err := sm.Resolve(ctx, agentCAKeyService, agentCAKeyEnvKey)
		if err == nil {
			return []byte(v), nil
		}
		if !errors.Is(err, secrets.ErrValueNotFound) {
			return nil, fmt.Errorf("read sealed agent CA key: %w", err)
		}
	}
	data, ok, err := readOptionalFile(filepath.Join(dataDir, agentCAKeyFilename))
	if err != nil || !ok {
		return nil, err
	}
	return data, nil
}

// readOptionalFile treats only a missing file as absent; any other read error is returned.
func readOptionalFile(path string) ([]byte, bool, error) {
	b, err := os.ReadFile(path) //nolint:gosec // operator-controlled data directory path, not user input
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return b, true, nil
}

// agentAddr reads APP_AGENT_ADDR, defaulting to defaultAgentAddr.
func agentAddr() string {
	addr := os.Getenv("APP_AGENT_ADDR")
	if addr == "" {
		addr = defaultAgentAddr
	}
	return addr
}

// Must match the gRPC server's TLS certificate or every agent's verification fails.
// Defaults to 127.0.0.1, correct only for single-machine testing.
func agentAdvertiseHost() string {
	host := os.Getenv("APP_AGENT_ADVERTISE_HOST")
	if host == "" {
		host = "127.0.0.1"
	}
	return host
}
