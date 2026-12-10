package builtin

import (
	"context"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/internal/core/adapt"
	"github.com/glincker/levelrail/internal/nodefailure"
)

// PlanEvacuation classifies the resources in input order. Priorities and room checks need the
// decision engine.
func (engine) PlanEvacuation(_ context.Context, r api.EvacRequest) (api.EvacPlan, error) {
	// ref: 8c0be7cd4b23
	return adapt.EvacPlanToAPI(nodefailure.ClassifyAll(adapt.EvacRequestToDomain(r))), nil
}
