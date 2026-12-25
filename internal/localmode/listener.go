package localmode

import (
	"context"
	"fmt"
)

// VerifyDevListener fails unless the running instance's own control plane holds 127.0.0.1:port.
func VerifyDevListener(ctx context.Context, dataDir string, port int) error {
	st, ok, err := ReadState(dataDir)
	if err != nil {
		return err
	}
	if !ok || (st.ChildPID <= 0 && st.PublisherID == "") {
		return fmt.Errorf("localmode: no running control plane recorded in %s (stopped or restarting)", dataDir)
	}
	holds := ownsLoopbackPort
	if st.PublisherID != "" {
		holds = publishesLoopbackPort
	}
	owned, err := holds(ctx, st, port)
	if err != nil {
		return fmt.Errorf("localmode: cannot confirm who listens on 127.0.0.1:%d: %w", port, err)
	}
	if !owned {
		return fmt.Errorf("localmode: the local control plane does not hold 127.0.0.1:%d, so another program may be listening there", port)
	}
	return nil
}
