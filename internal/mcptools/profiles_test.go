package mcptools

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

const jobProfileListingBudget = 6000

func TestJobProfiles(t *testing.T) {
	for _, profile := range []string{ProfileCoding, ProfileIncident, ProfileReview} {
		t.Run(profile, func(t *testing.T) {
			for _, name := range ProfileTools(profile) {
				m, ok := toolTable[name]
				if !ok {
					t.Errorf("%s names unknown tool %q", profile, name)
				} else if profile == ProfileReview && m.Class != ClassRead {
					t.Errorf("review must be read only, %q is %v", name, m.Class)
				}
			}
			if got, err := ParseToolProfile(strings.ToUpper(profile)); err != nil || got != profile {
				t.Errorf("ParseToolProfile(%q) = %q, %v", profile, got, err)
			}
			budget := jobProfileListingBudget
			key := "APP_MCP_TOKEN_BUDGET_" + strings.ToUpper(profile)
			if v := os.Getenv(key); v != "" {
				n, err := strconv.Atoi(v)
				if err != nil || n <= 0 {
					t.Fatalf("%s=%q is not a positive integer", key, v)
				}
				budget = n
			}
			tools := listAll(t, Options{Mode: ModeFull, AllowWrite: true, Profile: profile, OmitOutputSchemas: true})
			if len(tools) != len(ProfileTools(profile)) {
				t.Errorf("%s lists %d tools, want %d", profile, len(tools), len(ProfileTools(profile)))
			}
			if got := estimateTokens(t, tools); got > budget {
				t.Errorf("%s tools/list is ~%d tokens, over the %d budget%s", profile, got, budget, perToolReport(tools, 8))
			}
		})
	}
}
