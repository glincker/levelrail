package main

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/clitree"
)

func TestCommandTree_ResolvesNestedPaths(t *testing.T) {
	paths := []string{
		"apps tunnel", "apps schedule history", "apps drill", "apps rollout", "apps email test", "apps exposure check",
		"apps instances restart", "apps purge", "apps shares check",
		"apps build-hooks allow", "apps errors why", "apps alerts copy", "apps deploys budget set", "apps deploys note",
		"apps scan override", "apps secrets delivery", "apps git-source webhook repair", "apps env import",
		"apps previews groups teardown", "apps previews redeploy", "apps previews wake", "apps previews create", "apps previews open", "apps previews stop",
		"databases open", "databases bulk backup", "databases copies remove", "databases diff", "databases health", "databases drill schedule", "db open",
		"mail cert upload", "mail storage set", "mail ports open", "mail aliases add", "mail domains claim", "mail queue release",
		"nodes open", "nodes groups show", "nodes preflight", "nodes retire", "nodes label", "nodes domains", "nodes guardrails set", "nodes import", "nodes providers readiness",
		"pipelines lint", "pipelines edit", "pipelines rerun", "pipelines retry", "pipelines project retention", "clusters health", "clusters rollout",
		"firewall enable", "firewall disable", "firewall status", "functions settings", "functions versions", "functions rollback", "flags evaluate", "monitors cover",
		"setup do", "env apply", "env check", "env lint", "import platform vercel", "import platform railway", "import platform undo",
		"tokens rotate", "invites resend", "backup-targets delete", "backup-targets move", "backup-targets drill",
		"supply-chain policy set", "spend budget summary", "sso oidc test", "sso saml remove", "sso saml test",
	}
	for _, path := range paths {
		words := strings.Fields(path)
		node, ok := clitree.Tree[words[0]]
		for _, w := range words[1:] {
			if !ok || node == nil {
				ok = false
				break
			}
			node, ok = node.Subs[w]
		}
		if !ok {
			t.Errorf("clitree.Tree does not resolve %q", path)
		}
	}
}
