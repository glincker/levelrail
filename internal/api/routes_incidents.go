package api

import "net/http"

// Internal incidents (ADR 061). Reads need read:sensitive because timelines carry probe detail;
// writes are audited by the shared write gate. All answer 501 unless incidents are enabled.
func (rt *Router) registerIncidentRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/incidents", rt.requireAbilityForResource(AbilityReadSensitive, incidentsResource, rt.handleListIncidents))
	mux.HandleFunc("GET /api/v1/incidents/{id}", rt.requireAbilityForResource(AbilityReadSensitive, incidentsResource, rt.requireIncidentSight(rt.handleGetIncident)))
	mux.HandleFunc("GET /api/v1/incidents/{id}/timeline", rt.requireAbilityForResource(AbilityReadSensitive, incidentsResource, rt.requireIncidentSight(rt.handleIncidentChangeTimeline)))
	mux.HandleFunc("POST /api/v1/incidents", rt.requireAbilityForResource(AbilityWrite, incidentsResource, rt.handlePromoteIncident))
	mux.HandleFunc("POST /api/v1/incidents/{id}/ack", rt.requireAbilityForResource(AbilityWrite, incidentsResource, rt.requireIncidentSight(rt.handleAckIncident)))
	mux.HandleFunc("POST /api/v1/incidents/{id}/resolve", rt.requireAbilityForResource(AbilityWrite, incidentsResource, rt.requireIncidentSight(rt.handleResolveIncident)))
	mux.HandleFunc("POST /api/v1/incidents/{id}/notes", rt.requireAbilityForResource(AbilityWrite, incidentsResource, rt.requireIncidentSight(rt.handleAddIncidentNote)))
	mux.HandleFunc("PUT /api/v1/incidents/{id}/draft", rt.requireAbilityForResource(AbilityWrite, incidentsResource, rt.requireIncidentSight(rt.handleSaveIncidentDraft)))
	mux.HandleFunc("POST /api/v1/incidents/{id}/publish", rt.requireAbilityForResource(AbilityWrite, incidentsResource, rt.requireIncidentSight(rt.handlePublishIncident)))
	mux.HandleFunc("GET /api/v1/incidents/{id}/postmortem", rt.requireAbilityForResource(AbilityReadSensitive, incidentsResource, rt.requireIncidentSight(rt.handleGetIncidentPostmortem)))
	mux.HandleFunc("POST /api/v1/incidents/{id}/postmortem/draft", rt.requireAbilityForResource(AbilityWrite, incidentsResource, rt.requireIncidentSight(rt.handleDraftIncidentPostmortem)))
	mux.HandleFunc("PUT /api/v1/incidents/{id}/postmortem", rt.requireAbilityForResource(AbilityWrite, incidentsResource, rt.requireIncidentSight(rt.handleSaveIncidentPostmortem)))
	mux.HandleFunc("POST /api/v1/incidents/{id}/postmortem/publish", rt.requireAbilityForResource(AbilityWrite, incidentsResource, rt.requireIncidentSight(rt.handlePublishIncidentPostmortem)))
	mux.HandleFunc("GET /api/v1/incidents/{id}/case", rt.requireAbilityForResource(AbilityReadSensitive, incidentsResource, rt.requireIncidentSight(rt.handleGetIncidentCase)))
	mux.HandleFunc("GET /api/v1/incidents/{id}/postmortem/issues", rt.requireAbilityForResource(AbilityReadSensitive, incidentsResource, rt.requireIncidentSight(rt.handleListActionItemIssues)))
	mux.HandleFunc("POST /api/v1/incidents/{id}/postmortem/issues", rt.requireAbilityForResource(AbilityWriteSensitive, incidentsResource, rt.requireIncidentSight(rt.handleCreateActionItemIssue)))
}
