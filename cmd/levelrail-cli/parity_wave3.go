package main

// parityWave3Verbs adds read and common write routes to groups that already exist.
// ask marks writes that change access or keys, so scripts must pass --yes.
func parityWave3Verbs() map[string]map[string]extraVerb {
	// ref: 1ca271ec6262
	return map[string]map[string]extraVerb{
		"apps": {
			"deploy-attempts": {pv: pathVerb{mGet, "/api/v1/apps-deploy-attempts", "", 0, "recent deploy attempts across all apps, filter through --param", false}, params: true},
			"container-files": {pv: pathVerb{mGet, "/api/v1/apps/%s/container-files", "<name>", 1, "list files inside the running container, folder through --param path=/", false}, params: true},
		},
		"auth": {
			"device-requests":       {pv: pathVerb{mGet, "/api/v1/auth/device/requests", "", 0, "CLI sign-in requests waiting for you to approve", false}},
			"device-approve":        {pv: pathVerb{mPost, "/api/v1/auth/device/%s/approve", "<user-code>", 1, "let a CLI sign in", false}, ask: "approve the CLI sign-in"},
			"device-deny":           {pv: pathVerb{mPost, "/api/v1/auth/device/%s/deny", "<user-code>", 1, "refuse a CLI sign-in", false}, ask: "deny the CLI sign-in"},
			"revoke-other-sessions": {pv: pathVerb{mPost, "/api/v1/auth/sessions/revoke-others", "", 0, "sign out every session except this one", false}, ask: "sign out all other sessions"},
		},
		"backups": {
			"local-status":       {pv: pathVerb{mGet, "/api/v1/backup-targets/local-status", "", 0, "state of the on-host backup target", false}},
			"encryption-key-ack": {pv: pathVerb{mPost, "/api/v1/backups/encryption-key/ack", "", 0, "confirm you saved the backup encryption key", false}, ask: "confirm the backup key is saved"},
		},
		"search": {
			"suggest": {pv: pathVerb{mGet, "/api/v1/search/suggest", "", 0, "search suggestions, text through --param q=<text>", false}, params: true},
		},
		"system": {
			"cli-console-commands": {pv: pathVerb{mGet, "/api/v1/system/cli-console/commands", "", 0, "commands the dashboard console allows", false}},
		},
		"dns": {
			"zone-discover": {pv: pathVerb{mGet, "/api/v1/dns/zones/%s/discover", "<zone>", 1, "find records that already exist in a zone", false}},
		},
		"firewall": {
			"edge-series": {pv: pathVerb{mGet, "/api/v1/firewall/edge/series", "", 0, "edge firewall hits over time, range through --param", false}, params: true},
		},
		"registry": {
			"dockerhub-search": {pv: pathVerb{mGet, "/api/v1/dockerhub/search", "", 0, "search Docker Hub, text through --param q=<text>", false}, params: true},
			"dockerhub-tags":   {pv: pathVerb{mGet, "/api/v1/dockerhub/repositories/%s/%s/tags", "<namespace> <repo>", 2, "tags of a Docker Hub repository", false}, params: true},
		},
		"nodes": {
			"provider-hub":   {pv: pathVerb{mGet, "/api/v1/node-providers/%s/hub", "<provider>", 1, "one summary of a provider: plugin, credential state, servers, spend and activity", false}, params: true},
			"provider-spend": {pv: pathVerb{mGet, "/api/v1/node-providers/%s/spend", "<provider>", 1, "what a node provider has billed this month", false}, params: true},
		},
		"settings": {
			"ingress-check":      {pv: pathVerb{mGet, "/api/v1/settings/ingress/check", "", 0, "check that the ingress settings are reachable", false}},
			"runtime-onboarding": {pv: pathVerb{mGet, "/api/v1/settings/runtime/onboarding", "", 0, "runtime setup steps still open", false}},
		},
		"orgs": {
			"activity-feed": {pv: pathVerb{mGet, "/api/v1/organizations/%s/activity", "<org-id>", 1, "recent activity in an organization", false}, params: true},
		},
		"git": {
			"connection-access": {pv: pathVerb{mGet, "/api/v1/git-connections/%s/access", "<id>", 1, "repositories a git connection can reach", false}},
			"connection-rotate": {pv: pathVerb{mPost, "/api/v1/git-connections/%s/rotate", "<id>", 1, "rotate the credential of a git connection", false}, ask: "rotate the git connection credential"},
		},
		"migrate": {
			"app-session-volumes": {pv: pathVerb{mGet, "/api/v1/migration/apps/sessions/%s/volumes", "<session-id>", 1, "volumes of an app migration session", false}},
			"app-session-events":  {pv: pathVerb{mGet, "/api/v1/migration/apps/sessions/%s/events", "<session-id>", 1, "event log of an app migration session", false}, params: true},
			"app-session-cutover": {pv: pathVerb{mGet, "/api/v1/migration/apps/sessions/%s/cutover", "<session-id>", 1, "cutover plan of an app migration session", false}},
		},
		"upgrade": {
			"smoke-status": {pv: pathVerb{mGet, "/api/v1/updates/self-upgrade/smoke", "", 0, "result of the post-upgrade smoke check", false}},
			"attempt-fix":  {pv: pathVerb{mPost, "/api/v1/updates/self-upgrade/attempts/%s/fix", "<attempt-id>", 1, "try the suggested fix for a failed upgrade", false}, ask: "run the upgrade fix for attempt"},
		},
	}
}
