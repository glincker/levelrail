package main

import (
	"context"
	"time"

	"github.com/glincker/levelrail/internal/eventhook/eventtypes"
	"github.com/glincker/levelrail/internal/store"
)

// eventedIncidents announces lifecycle changes from every writer, the API and the background openers alike.
type eventedIncidents struct {
	*store.DB
	emit func(string, map[string]any)
}

func (s *bootState) incidentStore() eventedIncidents {
	// ref: bca593df123c
	return eventedIncidents{DB: s.db, emit: func(typ string, data map[string]any) {
		if s.apiRouter != nil {
			s.apiRouter.EmitEvent(typ, data)
		}
	}}
}

// CreateInternalStatusIncident saves the incident, then announces it.
func (e eventedIncidents) CreateInternalStatusIncident(ctx context.Context, in store.InternalStatusIncident) error {
	if err := e.DB.CreateInternalStatusIncident(ctx, in); err != nil {
		return err
	}
	e.announce(eventtypes.IncidentOpened, in.ID, in.Source)
	return nil
}

// SetStatusIncidentInternalState saves the state, then announces a resolve or a reopen.
func (e eventedIncidents) SetStatusIncidentInternalState(ctx context.Context, id, state, by string, at time.Time) error {
	if err := e.DB.SetStatusIncidentInternalState(ctx, id, state, by, at); err != nil {
		return err
	}
	var typ string
	switch state {
	case store.IncidentStateResolved:
		typ = eventtypes.IncidentResolved
	case store.IncidentStateTriggered:
		typ = eventtypes.IncidentOpened
	default:
		return nil
	}
	// The change is saved: a failed read only costs the source field.
	source := ""
	if inc, err := e.GetInternalStatusIncident(ctx, id); err == nil {
		source = inc.Source
	}
	e.announce(typ, id, source)
	return nil
}

// announce sends ids and a link only, so hostile alert or log text never reaches a receiver.
func (e eventedIncidents) announce(typ, id, source string) {
	e.emit(typ, map[string]any{"incident_id": id, "source": source, "path": "/api/v1/incidents/" + id})
}
