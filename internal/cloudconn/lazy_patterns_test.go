package cloudconn

import (
	"regexp"
	"testing"
)

// A lazy pattern panics on first use, so compile every one here.
func TestLazyPatternsCompile(_ *testing.T) {
	_ = []*regexp.Regexp{
		awsRegionRe(),
		awsAccountRe(),
		awsRoleARNRe(),
		awsSessionRe(),
		namePrefixRe(),
		externalIDRe(),
		stackNameRe(),
		hostedZoneRe(),
		s3HostRe(),
		roleNameRe(),
		principalRe(),
		vaultRoleRe(),
		vaultMountRe(),
		ocidRe(),
		ociRegionRe(),
		fingerprintRe(),
		policyNameRe(),
		namespaceRe(),
	}
}
