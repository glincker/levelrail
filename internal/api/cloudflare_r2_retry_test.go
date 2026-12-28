package api

import (
	"context"
	"errors"
	"testing"
	"time"
)

type lateKeyTester struct{ fails int }

func (l *lateKeyTester) TestTarget(context.Context, string) error {
	if l.fails--; l.fails >= 0 {
		return errors.New("access denied")
	}
	return nil
}

func TestNewBackupTargetCheckWaitsOnlyForMintedKeys(t *testing.T) {
	old := r2NewKeyRetry
	r2NewKeyRetry = time.Millisecond
	t.Cleanup(func() { r2NewKeyRetry = old })
	rt, _ := newTestRouter(t)
	for minted, want := range map[bool]bool{true: true, false: false} {
		rt.backupTargetTester = &lateKeyTester{fails: 2}
		if got := rt.testNewBackupTarget(context.Background(), "id", minted); got.OK != want {
			t.Errorf("minted %v: ok = %v, want %v", minted, got.OK, want)
		}
	}
}
