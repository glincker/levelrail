package dbaccess

import (
	"errors"
	"strings"
	"testing"
)

func TestRegrantSQL(t *testing.T) {
	sql, err := RegrantSQL(`re"port`, "shop-staging", PresetReadOnly)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`rolname = 're"port'`, `GRANT SELECT ON ALL TABLES IN SCHEMA public TO "re""port";`, `FOR ROLE "shop-staging"`} {
		if !strings.Contains(sql, want) {
			t.Errorf("missing %q in\n%s", want, sql)
		}
	}
	if strings.Contains(sql, "COMMIT") || strings.Contains(sql, "INSERT") {
		t.Errorf("a read only grant must stay read only and inside the caller's transaction:\n%s", sql)
	}
	for _, role := range []string{"", "a$lr_grant$b", "a\nb"} {
		if _, err := RegrantSQL(role, "shop", PresetOwner); !errors.Is(err, ErrRoleName) {
			t.Errorf("role %q = %v, want ErrRoleName", role, err)
		}
	}
	if _, err := RegrantSQL("a", "shop", "superuser"); !errors.Is(err, ErrPreset) {
		t.Errorf("unknown preset = %v", err)
	}
}
