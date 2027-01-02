package api

import "net/http"

// registerProxyRepoRoutes: proxy configuration repositories. They are checked
// and reported only; no route writes to a repository or to a proxy.
func (rt *Router) registerProxyRepoRoutes(mux *http.ServeMux) {
	// ref: 8b750ae2cf24
	// List connected proxy configuration repositories, each with its newest release. No credential or file content.
	mux.HandleFunc("GET /api/v1/proxy-repos", rt.requireAbility(AbilityRoot, rt.handleListProxyRepos))
	// Connect a proxy configuration repository: name, https repo_url, branch, path, engine (nginx, haproxy or traefik), target label and an optional git connection_id on the same host. Check only. Audited.
	mux.HandleFunc("POST /api/v1/proxy-repos", rt.requireAbility(AbilityRoot, rt.handleCreateProxyRepo))
	// One proxy repository with its newest release.
	mux.HandleFunc("GET /api/v1/proxy-repos/{name}", rt.requireAbilityForResource(AbilityRoot, proxyRepoResourceFromPath, rt.handleGetProxyRepo))
	// Disconnect a proxy repository and delete its history. Returns what was removed. The repository and the proxy are not touched. Audited.
	mux.HandleFunc("DELETE /api/v1/proxy-repos/{name}", rt.requireAbilityForResource(AbilityRoot, proxyRepoResourceFromPath, rt.handleDeleteProxyRepo))
	// Fetch the branch head and check it now in a container with no network. Returns the release, with verdict passed, failed or could_not_check. 429 inside proxy.repo_min_check_gap_seconds. Audited.
	mux.HandleFunc("POST /api/v1/proxy-repos/{name}/check", rt.requireAbilityForResource(AbilityRoot, proxyRepoResourceFromPath, rt.handleCheckProxyRepo))
	// The newest releases of a proxy repository: commit, author, verdict, findings with file and line, checker image and output.
	mux.HandleFunc("GET /api/v1/proxy-repos/{name}/releases", rt.requireAbilityForResource(AbilityRoot, proxyRepoResourceFromPath, rt.handleListProxyReleases))
	// Rotate the signing secret of the proxy repository webhook and return it once with Cache-Control no-store; no GET ever returns it. Root only, audited. 501 without a master key.
	mux.HandleFunc("POST /api/v1/proxy-repos/{name}/webhook-secret/rotate", rt.requireAbilityForResource(AbilityRoot, proxyRepoResourceFromPath, rt.handleRotateProxyRepoWebhookSecret))
	// Git push webhook for a proxy repository: no session, authenticated only by X-Hub-Signature-256 or X-Gitlab-Token against the repository's webhook secret. A push to the configured branch starts one check; the commit and files are read from the git host, never from the payload. Unknown repository and a bad signature answer the same 404. Returns 202 without waiting, with ignored when nothing was started.
	mux.HandleFunc("POST /api/v1/hooks/proxy-repos/{name}", rt.handleProxyRepoWebhook)
}
