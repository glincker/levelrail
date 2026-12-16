package api

import "net/http"

func (rt *Router) registerDigitalOceanHubRoutes(mux *http.ServeMux) {
	// ref: 47e47847e48c
	// Returns the DigitalOcean connection and the last token check, never the token.
	mux.HandleFunc("GET /api/v1/digitalocean", rt.requireAbility(AbilityRoot, rt.handleGetDigitalOceanHub))
	// Validates a DigitalOcean API token, stores it in the secrets manager and records which inventory it can read.
	mux.HandleFunc("PUT /api/v1/digitalocean", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvAll, rt.handlePutDigitalOceanHub)))
	// Re-runs the read-only check of the stored DigitalOcean token.
	mux.HandleFunc("POST /api/v1/digitalocean/recheck", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvAll, rt.handleRecheckDigitalOceanHub)))
	// Disconnects DigitalOcean and deletes the stored token.
	mux.HandleFunc("DELETE /api/v1/digitalocean", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvAll, rt.handleDeleteDigitalOceanHub)))
	// Lists droplets, regions, sizes, domains, domain records (domain), volumes, firewalls, load balancers or Kubernetes clusters (kind, limit, offset), served from a short cache.
	mux.HandleFunc("GET /api/v1/digitalocean/inventory", rt.requireAbility(AbilityRoot, rt.hubReadTTL(digitalOceanCacheKind, rt.digitalOceanTTL, rt.handleDigitalOceanInventory)))
	// Runs power_on, power_cycle, reboot, shutdown or power_off (step-up) on a droplet; dry_run answers the plan and the action id is polled on /actions/{id}.
	mux.HandleFunc("POST /api/v1/digitalocean/droplets/{id}/actions/{action}", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvDigitalOcean, rt.handleDigitalOceanDropletAction)))
	// Starts a snapshot of a droplet named in the body; dry_run answers the plan.
	mux.HandleFunc("POST /api/v1/digitalocean/droplets/{id}/snapshot", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvDigitalOcean, rt.handleDigitalOceanDropletSnapshot)))
	// Replaces the tags of a droplet; dry_run lists the tags to add and remove.
	mux.HandleFunc("PUT /api/v1/digitalocean/droplets/{id}/tags", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvDigitalOcean, rt.handleDigitalOceanDropletTags)))
	// Replaces the inbound and outbound rules of a firewall; a change that removes rules needs step-up, dry_run answers the plan.
	mux.HandleFunc("PUT /api/v1/digitalocean/firewalls/{id}/rules", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvDigitalOcean, rt.handleDigitalOceanFirewallRules)))
	// Adds a DNS record to a domain; dry_run answers the plan.
	mux.HandleFunc("POST /api/v1/digitalocean/domains/{domain}/records", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvDigitalOcean, rt.handleDigitalOceanRecordCreate)))
	// Updates a DNS record of a domain; fields left out keep their current value, dry_run answers the plan.
	mux.HandleFunc("PUT /api/v1/digitalocean/domains/{domain}/records/{id}", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvDigitalOcean, rt.handleDigitalOceanRecordUpdate)))
	// Deletes a DNS record of a domain after step-up; dry_run answers the plan.
	mux.HandleFunc("DELETE /api/v1/digitalocean/domains/{domain}/records/{id}", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvDigitalOcean, rt.handleDigitalOceanRecordDelete)))
	// Reads the status of one DigitalOcean action started by a write.
	mux.HandleFunc("GET /api/v1/digitalocean/actions/{id}", rt.requireAbility(AbilityRoot, rt.handleGetDigitalOceanAction))
}
