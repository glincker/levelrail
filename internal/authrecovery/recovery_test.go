package authrecovery

import "testing"

func TestEvaluateLevel(t *testing.T) {
	good := Inputs{DeliveryConfigured: true, DeliveryVerified: true, AccountEmailSet: true, AccountEmailProven: true, CodeLogin: true, CodesWarnBelow: 3}
	tests := []struct {
		name string
		mod  func(*Inputs)
		want Level
	}{
		{"all good", func(*Inputs) {}, LevelSafe},
		{"no second admin stays safe", func(i *Inputs) { i.OtherAdmin = false }, LevelSafe},
		{"no delivery, no other way", func(i *Inputs) { i.DeliveryConfigured, i.DeliveryVerified = false, false }, LevelExposed},
		{"no delivery, second admin", func(i *Inputs) { i.DeliveryConfigured, i.DeliveryVerified, i.OtherAdmin = false, false, true }, LevelAtRisk},
		{"untested delivery", func(i *Inputs) { i.DeliveryVerified = false }, LevelAtRisk},
		{"no account email", func(i *Inputs) { i.AccountEmailSet, i.AccountEmailProven = false, false }, LevelExposed},
		{"low recovery codes", func(i *Inputs) { i.TwoFactor, i.CodesRemaining = true, 2 }, LevelAtRisk},
		{"enough recovery codes", func(i *Inputs) { i.TwoFactor, i.CodesRemaining = true, 8 }, LevelSafe},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := good
			tt.mod(&in)
			if got, _ := Evaluate(in); got != tt.want {
				t.Fatalf("level = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestMaskEmail(t *testing.T) {
	if got := MaskEmail("jane@example.com"); got != "j***@example.com" {
		t.Fatalf("got %q", got)
	}
	if got := MaskEmail("nope"); got != "" {
		t.Fatalf("got %q", got)
	}
}
