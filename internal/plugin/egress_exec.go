package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/plugin/egress"
)

const (
	egressExecSocket = "/tmp/policy.sock"
	egressBinary     = "/app/levelrail"
	maxExecReply     = 1 << 20
)

// execRunner is the optional docker capability the exec control path needs.
type execRunner interface {
	ExecWithInput(ctx context.Context, containerID string, cmd []string, stdin io.Reader) (io.ReadCloser, error)
}

func (m *Manager) execControl() bool { return m.cfg.EgressControl == EgressControlExec }

// execInSidecar runs one control verb inside the running sidecar and returns its stdout.
// No listener is added: the sidecar's own socket never leaves its container.
func (m *Manager) execInSidecar(ctx context.Context, verb string, stdin []byte) ([]byte, error) {
	ex, ok := m.docker.(execRunner)
	if !ok {
		return nil, errors.New("egress control: docker client cannot exec")
	}
	st, err := m.docker.InspectByName(ctx, m.egressName())
	if err != nil {
		return nil, fmt.Errorf("inspect egress proxy: %w", err)
	}
	if st == nil || !st.Running {
		return nil, errors.New("egress control: sidecar not running")
	}
	rc, err := ex.ExecWithInput(ctx, st.ID, []string{egressBinary, "plugin-egress", verb}, bytes.NewReader(stdin))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	return io.ReadAll(io.LimitReader(rc, maxExecReply))
}

func (m *Manager) execPush(ctx context.Context, _ string, p egress.Policy) error {
	body, err := egress.EncodePolicy(p)
	if err != nil {
		return err
	}
	if _, err := m.execInSidecar(ctx, "push", body); err != nil {
		return fmt.Errorf("push policy: %w", err)
	}
	return nil
}

func (m *Manager) execDenials(ctx context.Context, _ string, timeout time.Duration) ([]egress.DenialCount, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, err := m.execInSidecar(ctx, "denials", nil)
	if err != nil {
		return nil, fmt.Errorf("read denials: %w", err)
	}
	var rows []egress.DenialCount
	if err := json.Unmarshal(out, &rows); err != nil {
		return nil, fmt.Errorf("read denials: %w", err)
	}
	return rows, nil
}
