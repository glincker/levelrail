package deploy

import (
	"context"
	"errors"
	"fmt"
	"maps"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

type processSaver interface {
	SaveServiceProcesses(ctx context.Context, service, newImage string, p map[string]spec.Process) error
}

// saveProcesses stores the spec's process definitions; a nil block keeps what is stored.
func (p *Pipeline) saveProcesses(ctx context.Context, req Request, desired store.DesiredService) error {
	procs := req.Service.Processes
	if procs == nil {
		return nil
	}
	saver, ok := p.store.(processSaver)
	if !ok {
		if len(procs) == 0 {
			return nil
		}
		return errors.New("processes: this deploy path cannot store them, refusing to deploy without the release gate")
	}
	if req.Preview {
		// A preview must not multiply queue consumers.
		procs = maps.Clone(procs)
		for _, name := range spec.WorkerNames(procs) {
			w, none := procs[name], 0
			w.Replicas = &none
			procs[name] = w
		}
	}
	if err := saver.SaveServiceProcesses(ctx, desired.Name, desired.Image, procs); err != nil {
		return fmt.Errorf("processes: %w", err)
	}
	return nil
}
