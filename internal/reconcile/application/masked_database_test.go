package application

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/dbbranch"
	"github.com/glincker/levelrail/internal/store"
)

type maskedStoreFake struct{ state string }

func (maskedStoreFake) GetDesiredDatabase(context.Context, string) (*store.DesiredDatabase, error) {
	return &store.DesiredDatabase{Name: "copy", Engine: store.EnginePostgres}, nil
}

func (f maskedStoreFake) GetDatabaseBranch(context.Context, string) (store.DatabaseBranch, error) {
	return store.DatabaseBranch{Mode: dbbranch.ModeAnonymized, State: f.state}, nil
}

func TestMaskedCopyIsNotConnectableUntilReady(t *testing.T) {
	for state, ok := range map[string]bool{dbbranch.StateRequested: false, dbbranch.StateMasking: false, dbbranch.StateFailed: false, dbbranch.StateReady: true} {
		c := &Controller{databases: maskedStoreFake{state: state}}
		if err := c.checkMaskedCopy(context.Background(), "copy"); (err == nil) != ok {
			t.Errorf("%s: err = %v", state, err)
		}
	}
}
