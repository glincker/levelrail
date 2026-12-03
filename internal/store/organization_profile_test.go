package store

import (
	"context"
	"errors"
	"testing"
)

func TestOrganizationProfile_SlugUniqueAndAvatar(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	for _, id := range []string{"org_a", "org_b"} {
		if err := db.SaveOrganization(ctx, Organization{ID: id, Name: id, CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
			t.Fatal(err)
		}
	}
	slug, other := "acme-co", "ACME-CO"
	if _, err := db.UpdateOrganizationProfile(ctx, "org_a", OrgProfilePatch{Slug: &slug}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpdateOrganizationProfile(ctx, "org_b", OrgProfilePatch{Slug: &other}); !errors.Is(err, ErrOrgSlugTaken) {
		t.Errorf("duplicate slug error = %v, want ErrOrgSlugTaken", err)
	}
	def := "team-x"
	if _, err := db.UpdateOrganizationProfile(ctx, DefaultTeamID, OrgProfilePatch{Slug: &def}); err == nil {
		t.Error("the default organization accepted a slug")
	}
	if err := db.SetOrganizationAvatar(ctx, "org_a", OrgAvatar{Mime: "image/png", Bytes: []byte{1}, SHA: "abc"}); err != nil {
		t.Fatal(err)
	}
	if o, _ := db.GetOrganization(ctx, "org_a"); o.AvatarSHA != "abc" {
		t.Errorf("avatar sha = %q", o.AvatarSHA)
	}
	if err := db.DeleteOrganizationAvatar(ctx, "org_a"); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteOrganizationAvatar(ctx, "org_a"); !errors.Is(err, ErrOrgAvatarNotFound) {
		t.Errorf("second delete = %v", err)
	}
}

func TestOrganizationDesign_DefaultsAndValidation(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveOrganization(ctx, Organization{ID: "org_d", Name: "d", CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	o, _ := db.GetOrganization(ctx, "org_d")
	if o.Banner != "default" || o.Accent != "blue" || o.ProjectCount != 0 || o.AppCount != 0 || o.MemberCount != 0 {
		t.Errorf("defaults = %q %q %d", o.Banner, o.Accent, o.ProjectCount)
	}
	b, a := "aurora", "rose"
	got, err := db.UpdateOrganizationProfile(ctx, "org_d", OrgProfilePatch{Banner: &b, Accent: &a})
	if err != nil || got.Banner != "aurora" || got.Accent != "rose" {
		t.Fatalf("update = %+v, %v", got, err)
	}
	bad := "neon"
	if _, err := db.UpdateOrganizationProfile(ctx, "org_d", OrgProfilePatch{Banner: &bad}); !errors.Is(err, ErrInvalidOrgBanner) {
		t.Errorf("bad banner = %v", err)
	}
	if _, err := db.UpdateOrganizationProfile(ctx, "org_d", OrgProfilePatch{Accent: &bad}); !errors.Is(err, ErrInvalidOrgAccent) {
		t.Errorf("bad accent = %v", err)
	}
}
