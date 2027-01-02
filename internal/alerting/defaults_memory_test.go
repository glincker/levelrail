package alerting

import (
	"context"
	"testing"
)

func TestSeedDefaultsNodeMemory(t *testing.T) {
	const id = "default-node-memory"
	ctx := context.Background()
	tests := []struct {
		name     string
		existing []Rule
		want     bool
	}{
		{"enabled on a clean install", nil, true},
		{"off when the operator has a memory rule", []Rule{{ID: "mine", ResourceID: DefaultRuleResource, Kind: KindNodeMemory, Enabled: true}}, false},
		{"off when the operator has a usage rule", []Rule{{ID: "mine", ResourceID: DefaultRuleResource, Kind: KindNodeResourceUsage, Enabled: true}}, false},
		{"a disabled operator rule does not count", []Rule{{ID: "mine", ResourceID: DefaultRuleResource, Kind: KindNodeMemory}}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := newTestDB(t)
			for _, r := range tt.existing {
				if err := db.SaveRule(ctx, r); err != nil {
					t.Fatal(err)
				}
			}
			if err := db.SeedDefaults(ctx, DefaultsConfig{}); err != nil {
				t.Fatal(err)
			}
			r, err := db.GetRule(ctx, id)
			if err != nil || r.Kind != KindNodeMemory || r.Enabled != tt.want {
				t.Fatalf("rule = %+v, err %v; want enabled=%v", r, err, tt.want)
			}
		})
	}
}
