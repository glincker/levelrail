package main

import (
	"context"
	"flag"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

const composePolicyUsage = "[--override-policy --override-policy-reason R --override-policy-codes C]"

// composePolicyFlags are the "apps deploy" policy override flags on a compose apply.
type composePolicyFlags struct {
	on            bool
	reason, codes string
}

func (p *composePolicyFlags) register(fs *flag.FlagSet) {
	// ref: 92d56ca1a190
	fs.BoolVar(&p.on, "override-policy", false, "deploy even though a deploy policy blocks it (requires root, --override-policy-reason and --override-policy-codes)")
	fs.StringVar(&p.reason, "override-policy-reason", "", "why this deploy overrides the policy, recorded on the app timeline")
	fs.StringVar(&p.codes, "override-policy-codes", "", "comma-separated violation codes to accept, as printed by the refused deploy")
}

func (p composePolicyFlags) validate() error {
	if p.on && strings.TrimSpace(p.reason) == "" {
		return newValidationError("--override-policy needs --override-policy-reason")
	}
	return nil
}

func (p composePolicyFlags) context(ctx context.Context) context.Context {
	if !p.on {
		return ctx
	}
	return apiclient.WithPolicyOverride(ctx, apiclient.PolicyOverride{Reason: p.reason, Codes: splitCSV(p.codes)})
}
