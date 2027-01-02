package store

import (
	"errors"
	"slices"
	"testing"
)

func TestParkedDomain_WAFExclusionsFollowTheTeam(t *testing.T) {
	for name, tc := range map[string]struct {
		team string
		want []int
	}{
		"same team":  {DefaultTeamID, []int{942100}},
		"other team": {"org_other", nil},
	} {
		t.Run(name, func(t *testing.T) {
			db, ctx := seedParkedSettings(t)
			if _, err := db.ExecContext(ctx, `UPDATE domain_waf SET excluded_rule_ids = '[942100]'`); err != nil {
				t.Fatal(err)
			}
			if err := db.ParkServiceDomain(ctx, "web", "a.example.com", "admin", ""); err != nil {
				t.Fatal(err)
			}
			if tc.team != DefaultTeamID {
				if err := db.SaveOrganization(ctx, Organization{ID: tc.team, Name: "other", CreatedAt: "2026-01-01T00:00:00Z"}); err != nil {
					t.Fatal(err)
				}
				for _, q := range []string{
					`INSERT INTO projects (id, name, created_at, org_id) VALUES ('proj_other', 'other', '2026-01-01T00:00:00Z', 'org_other')`,
					`UPDATE desired_services SET project_id = 'proj_other' WHERE name = 'api'`,
				} {
					if _, err := db.ExecContext(ctx, q); err != nil {
						t.Fatal(err)
					}
				}
			}
			attachCtx := ctx
			if tc.team != DefaultTeamID {
				var taken *ErrDomainTaken
				if _, err := db.AttachParkedDomainWith(ctx, "a.example.com", "api", true); !errors.As(err, &taken) || taken.Reason != DomainTakenHeld {
					t.Fatalf("attach without root = %v, want the release hold", err)
				}
				// Only root may hand a held name to another team.
				attachCtx = WithDomainClaimCaller(ctx, func() bool { return true }, "")
			}
			if _, err := db.AttachParkedDomainWith(attachCtx, "a.example.com", "api", true); err != nil {
				t.Fatal(err)
			}
			got, found, err := db.GetDomainWAF(ctx, "a.example.com")
			if err != nil || !found || !slices.Equal(got.ExcludedRuleIDs, tc.want) {
				t.Fatalf("waf = %+v, %v, %v, want exclusions %v", got, found, err, tc.want)
			}
		})
	}
}

func TestMoveServiceDomain_WAFExclusionsFollowTheTeam(t *testing.T) {
	for name, tc := range map[string]struct {
		team string
		want []int
	}{
		"same team":  {DefaultTeamID, []int{942100}},
		"other team": {"org_other", nil},
	} {
		t.Run(name, func(t *testing.T) {
			db, ctx := seedParkedSettings(t)
			if _, err := db.ExecContext(ctx, `UPDATE domain_waf SET excluded_rule_ids = '[942100]'`); err != nil {
				t.Fatal(err)
			}
			if tc.team != DefaultTeamID {
				if err := db.SaveOrganization(ctx, Organization{ID: tc.team, Name: "other", CreatedAt: "2026-01-01T00:00:00Z"}); err != nil {
					t.Fatal(err)
				}
				for _, q := range []string{
					`INSERT INTO projects (id, name, created_at, org_id) VALUES ('proj_other', 'other', '2026-01-01T00:00:00Z', 'org_other')`,
					`UPDATE desired_services SET project_id = 'proj_other' WHERE name = 'api'`,
				} {
					if _, err := db.ExecContext(ctx, q); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := db.MoveServiceDomain(ctx, "a.example.com", "web", "api"); err != nil {
				t.Fatal(err)
			}
			got, found, err := db.GetDomainWAF(ctx, "a.example.com")
			if err != nil || !found || !slices.Equal(got.ExcludedRuleIDs, tc.want) {
				t.Fatalf("waf = %+v, %v, %v, want exclusions %v", got, found, err, tc.want)
			}
		})
	}
}
