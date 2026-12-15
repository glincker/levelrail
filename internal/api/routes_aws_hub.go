package api

import "net/http"

func (rt *Router) registerAWSHubRoutes(mux *http.ServeMux) {
	// ref: d2fd1f632d58
	// Returns the AWS connection and the last credential check, never a key.
	mux.HandleFunc("GET /api/v1/aws", rt.requireAbility(AbilityRoot, rt.handleGetAWSHub))
	// Validates an AWS credential (access keys, or the server's own role), stores it in the secrets manager and records which inventory it can read.
	mux.HandleFunc("PUT /api/v1/aws", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvAll, rt.handlePutAWSHub)))
	// Re-runs the read-only check of the stored AWS credential.
	mux.HandleFunc("POST /api/v1/aws/recheck", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvAll, rt.handleRecheckAWSHub)))
	// Disconnects AWS and deletes the stored credential.
	mux.HandleFunc("DELETE /api/v1/aws", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvAll, rt.handleDeleteAWSHub)))
	// Lists EC2 instances, security groups, VPCs or Route53 hosted zones of the connected region (kind, limit, offset), served from a short cache.
	mux.HandleFunc("GET /api/v1/aws/inventory", rt.requireAbility(AbilityRoot, rt.hubReadTTL(awsCacheKind, rt.awsTTL, rt.handleAWSInventory)))
}
