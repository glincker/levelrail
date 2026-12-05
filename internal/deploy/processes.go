package deploy

import (
	"context"
	"errors"
	"maps"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

type processReader interface {
	GetServiceProcesses(ctx context.Context, service string) (map[string]spec.Process, error)
}

// processQuotaAdmitter checks what a deploy's workers add against quota; release runs after the save.
type processQuotaAdmitter interface {
	AdmitProcessQuota(ctx context.Context, desired store.DesiredService) (release func(), err error)
}

// attachProcesses hands the spec's process definitions to the desired save, so
// they pass the same ordering and revision checks. A nil block keeps what is stored.
func (p *Pipeline) attachProcesses(req Request, desired *store.DesiredService) error {
	// ref: 5749b1c80722
	procs := req.Service.Processes
	if procs == nil {
		return nil
	}
	if _, ok := p.store.(processReader); !ok {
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
	desired.ProcessUpdate = &procs
	return nil
}
