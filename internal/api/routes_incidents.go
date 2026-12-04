package api

import "net/http"

// Internal incidents (ADR 061). Reads need read:sensitive because timelines carry probe detail;
// writes are audited by the shared write gate. All answer 501 unless incidents are enabled.
func (rt *Router) registerIncidentRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/incidents", rt.requireAbilityForResource(AbilityReadSensitive, incidentsResource, rt.handleListIncidents))
	mux.HandleFunc("GET /api/v1/incidents/{id}", rt.requireAbilityForResource(AbilityReadSensitive, incidentsResource, rt.handleGetIncident))
	mux.HandleFunc("GET /api/v1/incidents/{id}/timeline", rt.requireAbilityForResource(AbilityReadSensitive, incidentsResource, rt.handleIncidentChangeTimeline))
	mux.HandleFunc("POST /api/v1/incidents", rt.requireAbilityForResource(AbilityWrite, incidentsResource, rt.handlePromoteIncident))
	mux.HandleFunc("POST /api/v1/incidents/{id}/ack", rt.requireAbilityForResource(AbilityWrite, incidentsResource, rt.handleAckIncident))
	mux.HandleFunc("POST /api/v1/incidents/{id}/resolve", rt.requireAbilityForResource(AbilityWrite, incidentsResource, rt.handleResolveIncident))
	mux.HandleFunc("POST /api/v1/incidents/{id}/notes", rt.requireAbilityForResource(AbilityWrite, incidentsResource, rt.handleAddIncidentNote))
	mux.HandleFunc("PUT /api/v1/incidents/{id}/draft", rt.requireAbilityForResource(AbilityWrite, incidentsResource, rt.handleSaveIncidentDraft))
	mux.HandleFunc("POST /api/v1/incidents/{id}/publish", rt.requireAbilityForResource(AbilityWrite, incidentsResource, rt.handlePublishIncident))
	mux.HandleFunc("GET /api/v1/incidents/{id}/postmortem", rt.requireAbilityForResource(AbilityReadSensitive, incidentsResource, rt.handleGetIncidentPostmortem))
	mux.HandleFunc("POST /api/v1/incidents/{id}/postmortem/draft", rt.requireAbilityForResource(AbilityWrite, incidentsResource, rt.handleDraftIncidentPostmortem))
	mux.HandleFunc("PUT /api/v1/incidents/{id}/postmortem", rt.requireAbilityForResource(AbilityWrite, incidentsResource, rt.handleSaveIncidentPostmortem))
	mux.HandleFunc("POST /api/v1/incidents/{id}/postmortem/publish", rt.requireAbilityForResource(AbilityWrite, incidentsResource, rt.handlePublishIncidentPostmortem))
}
