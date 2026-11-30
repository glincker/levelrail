package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func platformCtx(ctx context.Context, hosts map[string]string, err error) context.Context {
	return WithPlatformHosts(ctx, func(context.Context) (map[string]string, error) { return hosts, err })
}

func claimedDomain(t *testing.T, db *DB, domain string) bool {
	t.Helper()
	var n int
	if err := db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM service_domains WHERE domain = ?`, domain).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n > 0
}

func TestDomainClaimPlatformAndWildcardRules(t *testing.T) {
	hosts := map[string]string{"reg.example.com": "the built-in registry", "status.example.com": "the status page", "llm.example.com": `AI model "m"`}
	cases := []struct {
		name, domain string
		root         bool
		resolveErr   error
		wantErr      bool
	}{
		{"registry host refused", "reg.example.com", true, nil, true},
		{"status page host refused", "Status.example.com", true, nil, true},
		{"AI model host refused", "llm.example.com", true, nil, true},
		{"settings read error fails closed", "shop.example.com", true, errors.New("boom"), true},
		{"non-root wildcard refused", "*.shop.example.com", false, nil, true},
		{"root wildcard allowed", "*.shop.example.com", true, nil, false},
		{"plain host allowed", "shop.example.com", false, nil, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			db := openTestDB(t)
			err := saveApp(platformCtx(callerCtx(c.root), hosts, c.resolveErr), db, "web", "", c.domain)
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v, want error %v", err, c.wantErr)
			}
			if c.wantErr && claimedDomain(t, db, c.domain) {
				t.Fatalf("refused domain %q was stored", c.domain)
			}
			var wild *ErrWildcardNeedsRoot
			if c.name == "non-root wildcard refused" && !errors.As(err, &wild) {
				t.Fatalf("err = %v, want ErrWildcardNeedsRoot", err)
			}
		})
	}
}

func TestDomainClaimKeepsExistingWildcard(t *testing.T) {
	db := openTestDB(t)
	if err := saveApp(callerCtx(true), db, "web", "", "*.shop.example.com"); err != nil {
		t.Fatal(err)
	}
	if err := saveApp(callerCtx(false), db, "web", "", "*.shop.example.com", "a.example.com"); err != nil {
		t.Fatalf("non-root update with a kept wildcard refused: %v", err)
	}
}

// The platform list must be read before the claim transaction opens: a write
// through another connection inside it would wait on the single writer.
func TestDomainClaimResolvesPlatformHostsBeforeTx(t *testing.T) {
	db := openTestDB(t)
	resolver := func(ctx context.Context) (map[string]string, error) {
		wctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		_, err := db.ExecContext(wctx, `UPDATE ingress_settings SET primary_domain = primary_domain`)
		return map[string]string{}, err
	}
	ctx := WithPlatformHosts(callerCtx(false), resolver)
	if err := saveApp(ctx, db, "web", "", "shop.example.com"); err != nil {
		t.Fatalf("save with platform resolver: %v", err)
	}
}

func TestDomainClaimProjectHint(t *testing.T) {
	db := twoTeamDB(t)
	ctx := WithDomainClaimProject(callerCtx(false), "proj_b")
	if err := saveApp(ctx, db, "web", "", "shop.example.com"); err != nil {
		t.Fatal(err)
	}
	var team string
	if err := db.QueryRowContext(context.Background(), `SELECT team_id FROM service_domains WHERE domain = ?`, "shop.example.com").Scan(&team); err != nil {
		t.Fatal(err)
	}
	if team != "org_b" {
		t.Fatalf("first claim team = %q, want org_b", team)
	}
}
