package runtimesettings

// KeyWebhookRequireSignedCommits makes a git push deploy only when the provider reports a verified head commit.
const KeyWebhookRequireSignedCommits = "security.webhook_require_signed_commits"

func init() {
	Register(Definition{
		Key: KeyWebhookRequireSignedCommits, Category: CategorySecurity, Kind: KindBool, Default: "false",
		Env: "APP_WEBHOOK_REQUIRE_SIGNED_COMMITS", Apply: ApplyLive,
		Title:       "Require signed commits for webhook deploys",
		Description: "When on, a git push webhook deploys only if the payload reports the head commit as signature verified. Gitea and Forgejo send that flag; GitHub and GitLab push payloads do not, so their pushes are ignored while this is on.",
	})
}
