package main

// `mesh status` reads files the agent keeps on this host, so it answers with the control plane down.
// The snapshot types have no key fields, so no key can be printed.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/network"
)

const (
	meshStatusFilename  = "levelrail-agent-mesh-status.json"
	envMeshStatusPeriod = "APP_MESH_STATUS_INTERVAL"
	defaultMeshPeriod   = 30 * time.Second
	// A snapshot older than this many periods means nothing is writing it.
	meshStaleAfterPeriods = 3
)

type meshSnapshot struct {
	WrittenAt  time.Time          `json:"written_at"`
	Backend    string             `json:"backend"`
	Interface  string             `json:"interface,omitempty"`
	ListenPort int                `json:"listen_port,omitempty"`
	Address    string             `json:"address,omitempty"`
	Peers      []meshSnapshotPeer `json:"peers"`
}

type meshSnapshotPeer struct {
	NodeID        string    `json:"node_id"`
	Endpoint      string    `json:"endpoint,omitempty"`
	LastHandshake time.Time `json:"last_handshake,omitzero"`
	RxBytes       int64     `json:"rx_bytes"`
	TxBytes       int64     `json:"tx_bytes"`
}

func meshStatusPath() string {
	// ref: 83831df6bf98
	return filepath.Join(filepath.Dir(identityFilePath()), meshStatusFilename)
}

func meshStatusPeriod() time.Duration {
	d, err := time.ParseDuration(os.Getenv(envMeshStatusPeriod))
	if err != nil || d <= 0 {
		return defaultMeshPeriod
	}
	return d
}

func snapshotOf(st network.Status, now time.Time) meshSnapshot {
	out := meshSnapshot{WrittenAt: now.UTC(), Backend: string(st.Backend), Interface: st.Interface, ListenPort: st.ListenPort, Peers: []meshSnapshotPeer{}}
	if st.Address.IsValid() {
		out.Address = st.Address.String()
	}
	for _, p := range st.Peers {
		out.Peers = append(out.Peers, meshSnapshotPeer{
			NodeID: p.NodeID, Endpoint: p.Endpoint, LastHandshake: p.LastHandshake, RxBytes: p.TransferRx, TxBytes: p.TransferTx,
		})
	}
	return out
}

func writeMeshSnapshot(path string, snap meshSnapshot) error {
	raw, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// publishMeshStatus keeps the snapshot current until the returned stop runs, which also removes it.
func publishMeshStatus(ctx context.Context, status func(context.Context) (network.Status, error), path string, period time.Duration, logger *slog.Logger) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(period)
		defer tick.Stop()
		for {
			st, err := status(ctx)
			if err == nil {
				err = writeMeshSnapshot(path, snapshotOf(st, time.Now()))
			}
			if err != nil && ctx.Err() == nil {
				logger.Debug("mesh status not saved", slog.String("error", err.Error()))
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	return func() {
		cancel()
		<-done
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			logger.Debug("mesh status not removed", slog.String("error", err.Error()))
		}
	}
}

func runMeshCommand(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 || args[0] != "status" {
		_, _ = fmt.Fprintln(stderr, "usage: levelrail-agent mesh status")
		return 2
	}
	if err := printMeshStatus(stdout, time.Now()); err != nil {
		_, _ = fmt.Fprintln(stderr, "mesh status:", err)
		return 1
	}
	return 0
}

// Without a live snapshot the saved config still names the peers, but has no handshakes.
func printMeshStatus(out io.Writer, now time.Time) error {
	var snap meshSnapshot
	err := readJSONFile(meshStatusPath(), &snap)
	live := err == nil
	if errors.Is(err, fs.ErrNotExist) {
		err = readJSONFile(meshStatePath(), &snap)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("no mesh data in %s: the mesh is off, the agent never applied it, or APP_AGENT_IDENTITY_FILE differs", filepath.Dir(meshStatePath()))
	}
	if err != nil {
		return err
	}

	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	switch age := now.Sub(snap.WrittenAt).Round(time.Second); {
	case !live:
		_, _ = fmt.Fprintln(w, "Source:\tsaved config (agent not running, no live handshakes)")
	case age > meshStaleAfterPeriods*meshStatusPeriod():
		_, _ = fmt.Fprintf(w, "Source:\tstale, written %s ago (is the agent running?)\n", age)
	default:
		_, _ = fmt.Fprintf(w, "Source:\tagent, written %s ago\n", age)
	}
	for _, f := range [][2]string{{"Backend", snap.Backend}, {"Interface", snap.Interface}, {"Address", snap.Address}} {
		if f[1] != "" {
			_, _ = fmt.Fprintf(w, "%s:\t%s\n", f[0], f[1])
		}
	}
	if snap.ListenPort != 0 {
		_, _ = fmt.Fprintf(w, "Listen port:\t%d\n", snap.ListenPort)
	}
	_, _ = fmt.Fprintf(w, "Peers:\t%d\n", len(snap.Peers))
	if len(snap.Peers) > 0 {
		_, _ = fmt.Fprintln(w, "\nNODE\tENDPOINT\tLAST HANDSHAKE\tRX BYTES\tTX BYTES")
	}
	for _, p := range snap.Peers {
		endpoint, handshake := p.Endpoint, "never"
		if endpoint == "" {
			endpoint = "-"
		}
		switch {
		case !live:
			handshake = "unknown"
		case !p.LastHandshake.IsZero():
			handshake = now.Sub(p.LastHandshake).Round(time.Second).String() + " ago"
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%d\n", p.NodeID, endpoint, handshake, p.RxBytes, p.TxBytes)
	}
	return w.Flush()
}

func readJSONFile(path string, v any) error {
	raw, err := os.ReadFile(path) // #nosec G304 -- operator's own identity directory
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	return nil
}
