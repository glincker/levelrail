package main

// parityWave4Verbs adds common read and write routes to groups that already exist.
// ask marks writes that remove or replace something, so scripts must pass --yes.
func parityWave4Verbs() map[string]map[string]extraVerb {
	// ref: 2072e4a76698
	return map[string]map[string]extraVerb{
		"dashboards": {
			"import-url": {pv: pathVerb{mPost, "/api/v1/dashboards/import-url", "", 0, "import a dashboard from a URL, url through --set url=<link>", true}},
		},
		"onboarding": {
			"complete":     {pv: pathVerb{mPost, "/api/v1/onboarding/complete", "", 0, "mark the first-run setup as finished", false}},
			"progress-set": {pv: pathVerb{mPut, "/api/v1/onboarding/progress", "", 0, "save onboarding progress with --set key=value", true}},
		},
		"settings": {
			"runtime-onboarding-ack": {pv: pathVerb{mPost, "/api/v1/settings/runtime/onboarding/ack", "", 0, "dismiss the runtime setup steps", false}},
			"route53-test":           {pv: pathVerb{mPost, "/api/v1/settings/route53-dns/test", "", 0, "test the Route 53 DNS credentials, values through --set", true}},
		},
		"git": {
			"github-app-installed": {pv: pathVerb{mGet, "/api/v1/github-app/installed", "", 0, "where the GitHub App is installed", false}},
			"github-app-preview":   {pv: pathVerb{mGet, "/api/v1/github-app/register/preview", "", 0, "what registering the GitHub App would create", false}},
			"github-app-manual":    {pv: pathVerb{mPut, "/api/v1/github-app/manual", "", 0, "enter the GitHub App details by hand with --set key=value", true}, ask: "replace the GitHub App settings"},
		},
		"system": {
			"local-mode":           {pv: pathVerb{mGet, "/api/v1/local-mode", "", 0, "whether this instance runs in local mode", false}},
			"local-mode-reset":     {pv: pathVerb{mPost, "/api/v1/local-mode/reset", "", 0, "leave local mode and clear its demo state", false}, ask: "reset local mode"},
			"cli-console-session":  {pv: pathVerb{mGet, "/api/v1/system/cli-console/session", "", 0, "the dashboard console session in use", false}},
			"private-access-apply": {pv: pathVerb{mPost, "/api/v1/system/private-access/apply", "", 0, "apply the private access settings now", false}, ask: "apply the private access settings"},
			"dr-key-create":        {pv: pathVerb{mPost, "/api/v1/system/control-plane-dr/keys", "", 0, "create a disaster recovery key", false}, ask: "create a disaster recovery key"},
		},
		"orgs": {
			"banner-image":        {pv: pathVerb{mGet, "/api/v1/organizations/%s/banner-image", "<org-id>", 1, "banner image of an organization", false}},
			"banner-image-remove": {pv: pathVerb{mDelete, "/api/v1/organizations/%s/banner-image", "<org-id>", 1, "remove the banner image of an organization", false}, ask: "remove the banner image"},
			"banner-image-import": {pv: pathVerb{mPost, "/api/v1/organizations/%s/banner-image/import", "<org-id>", 1, "fetch a banner image from a URL with --set url=<link>", true}},
		},
		"migrate": {
			"app-session-cutover-verify": {pv: pathVerb{mGet, "/api/v1/migration/apps/sessions/%s/cutover/verify", "<session-id>", 1, "check an app migration is ready to cut over", false}},
			"exit-report":                {pv: pathVerb{mPost, "/api/v1/migration/exit-report", "", 0, "build a report for leaving another platform, values through --set", true}},
		},
		"sso": {
			"oidc-test-result": {pv: pathVerb{mGet, "/api/v1/sso/oidc/%s/test/result", "<provider>", 1, "result of the last OIDC sign-in test", false}},
			"saml-test-result": {pv: pathVerb{mGet, "/api/v1/sso/saml/connections/%s/test/result", "<id>", 1, "result of the last SAML sign-in test", false}},
		},
		"search": {
			"usage": {pv: pathVerb{mPost, "/api/v1/search/usage", "", 0, "record that a search result was picked, values through --set", true}},
		},
		"cloud": {
			"account-probe":        {pv: pathVerb{mPost, "/api/v1/cloud-accounts/%s/probe", "<id>", 1, "probe a cloud account for what it can reach", false}},
			"aws-control-identity": {pv: pathVerb{mGet, "/api/v1/cloud-accounts/aws/control-identity", "", 0, "the AWS identity Levelrail acts as", false}},
		},
		"apps": {
			"visual-compare": {pv: pathVerb{mGet, "/api/v1/apps/%s/deploys/visual-compare", "<name>", 1, "compare the pictures of two deploys, --param from=<id> and optionally to=<id>", false}, params: true},
		},
		"databases": {
			"session-cancel": {pv: pathVerb{mPost, "/api/v1/databases/%s/sessions/%s/cancel", "<name> <pid>", 2, "stop the statement one session is running", false}, ask: "cancel the running statement"},
			"external-parse": {pv: pathVerb{mPost, "/api/v1/external-databases/parse", "", 0, "split a connection string into its parts with --set url=<value>", true}},
		},
		"pipelines": {
			"graph-preview":   {pv: pathVerb{mPost, "/api/v1/pipelines/graph", "", 0, "build the stage graph of a pipeline, definition through --set", true}},
			"filters-preview": {pv: pathVerb{mPost, "/api/v1/pipelines/filters", "", 0, "check which pipelines match a filter, filter through --set", true}},
		},
	}
}
