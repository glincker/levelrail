package api

import (
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/squeeze"
)

// OpenAPIResponseTypes maps "METHOD path" (as in the route table) to a zero
// value of the Go type the handler writes on 200. The API reference generator
// reflects over these to emit component schemas, so they cannot drift from the code.
func OpenAPIResponseTypes() map[string]any {
	// ref: 594ecf57b5eb
	return map[string]any{
		"GET /api/v1/apps":                         []appListResource{},
		"GET /api/v1/apps/{name}":                  appWithRequests{},
		"GET /api/v1/apps/{name}/deploys":          []reconcile.Condition{},
		"GET /api/v1/apps/{name}/removal-plan":     appRemovalPlan{},
		"GET /api/v1/deploys/failed":               []failedDeployResource{},
		"GET /api/v1/databases":                    []databaseListResource{},
		"GET /api/v1/databases/{name}":             databaseListResource{},
		"GET /api/v1/nodes":                        []nodeResource{},
		"GET /api/v1/nodes/{id}":                   nodeResource{},
		"GET /api/v1/domains":                      []domainResource{},
		"GET /api/v1/system/status":                systemStatusResponse{},
		"GET /api/v1/auth/whoami":                  whoamiResponse{},
		"GET /api/v1/instance":                     instanceResource{},
		"GET /api/v1/client/connect-info":          clientConnectInfoResponse{},
		"GET /api/v1/inbox":                        []inboxItemResource{},
		"GET /api/v1/sleep/reclaimable":            squeeze.Report{},
		"POST /api/v1/apps/{name}/reclaim-limit":   squeezeLimitResource{},
		"DELETE /api/v1/apps/{name}/reclaim-limit": squeezeLimitResource{},
	}
}

// OpenAPIRequestTypes is OpenAPIResponseTypes for request bodies. Restart takes no body.
func OpenAPIRequestTypes() map[string]any {
	return map[string]any{
		"POST /api/v1/apps/{name}/deploys":                     deployTriggerRequest{},
		"POST /api/v1/apps/{name}/reclaim-limit":               squeezeLimitRequest{},
		"POST /api/v1/apps/{name}/deploys/{deployId}/rollback": deployTriggerRequest{},
		"POST /api/v1/auth/device/start":                       deviceStartRequest{},
		"POST /api/v1/auth/device/token":                       deviceTokenRequest{},
		"POST /api/v1/auth/tokens":                             createTokenRequest{},
		"POST /api/v1/apps":                                    appResource{},
		"PUT /api/v1/apps/{name}":                              appResource{},
		"POST /api/v1/databases":                               databaseResource{},
		"PUT /api/v1/inbox/preferences":                        inboxPrefsResource{},
		"POST /api/v1/instance/confirm-same":                   confirmSameInstanceRequest{},
	}
}
