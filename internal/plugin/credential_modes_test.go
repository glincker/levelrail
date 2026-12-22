package plugin

import (
	"strings"
	"testing"
)

const modeA = "  - id: ram-user\n    label: RAM user\n    summary: A scoped user\n    recommended: true\n    docs_url: https://docs.fakecloud.example/ram\n    fields:\n      - {name: access_key, label: Key, required: true}\n      - {name: secret_key, label: Secret, secret: true, required: true, hint: Shown once}\n"
const modeB = "  - id: sts-role\n    label: STS role\n    fields:\n      - {name: role_arn, label: Role, required: true}\n"

func TestCredentialModesManifestRules(t *testing.T) {
	long := strings.Repeat("a", 161)
	cases := []struct {
		name, extra, want string
	}{
		{"two modes", "credential_modes:\n" + modeA + modeB, ""},
		{"two recommended", "credential_modes:\n" + modeA + strings.Replace(modeB, "label: STS role", "label: STS role\n    recommended: true", 1), "recommended"},
		{"five modes", "credential_modes:\n" + modeA + modeB + "  - {id: m3, label: m3}\n  - {id: m4, label: m4}\n  - {id: m5, label: m5}\n", "at most 4"},
		{"http docs", "credential_modes:\n" + strings.Replace(modeA, "https://docs", "http://docs", 1), "https"},
		{"off domain docs", "credential_modes:\n" + strings.Replace(modeA, "docs.fakecloud.example", "docs.other.example", 1), "outbound domain"},
		{"both declared", "credential_fields:\n  - {name: token}\ncredential_modes:\n" + modeA, "not both"},
		{"duplicate ids", "credential_modes:\n" + modeA + modeA, "twice"},
		{"bad id", "credential_modes:\n  - {id: Bad_ID, label: x}\n", "mode id"},
		{"control in label", "credential_modes:\n  - {id: a, label: \"x\\u202ey\"}\n", "label"},
		{"control in summary", "credential_modes:\n  - {id: a, label: x, summary: \"x\\u0007\"}\n", "summary"},
		{"long summary", "credential_modes:\n  - {id: a, label: x, summary: " + long + "}\n", "summary"},
		{"long hint", "credential_modes:\n  - id: a\n    label: x\n    fields:\n      - {name: f, hint: " + strings.Repeat("h", 121) + "}\n", "hint"},
		{"reserved field name", "credential_modes:\n  - id: a\n    label: x\n    fields:\n      - {name: mode}\n", "reserved"},
		{"duplicate field in mode", "credential_modes:\n  - id: a\n    label: x\n    fields:\n      - {name: f}\n      - {name: f}\n", "twice"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := ParseManifest(cloudManifest(c.extra))
			if c.want == "" {
				if err != nil {
					t.Fatalf("want valid, got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("want error with %q, got %v", c.want, err)
			}
		})
	}
}

func TestEffectiveCredentialModes(t *testing.T) {
	m, err := ParseManifest(cloudManifest("credential_fields:\n  - {name: token, secret: true, required: true}\n"))
	if err != nil {
		t.Fatal(err)
	}
	modes := m.EffectiveCredentialModes()
	if len(modes) != 1 || modes[0].ID != DefaultCredentialModeID || len(modes[0].Fields) != 1 {
		t.Fatalf("implicit default mode: %+v", modes)
	}
	none, _ := ParseManifest(cloudManifest(""))
	if got := none.EffectiveCredentialModes(); got == nil || len(got) != 0 {
		t.Fatalf("no credentials must give an empty list, got %#v", got)
	}
	two, _ := ParseManifest(cloudManifest("credential_modes:\n" + modeA + modeB))
	if got, ok := PickCredentialMode(two.EffectiveCredentialModes(), ""); !ok || got.ID != "ram-user" {
		t.Fatalf("recommended mode must be the default: %+v %v", got, ok)
	}
	if _, ok := PickCredentialMode(two.EffectiveCredentialModes(), "nope"); ok {
		t.Fatal("unknown mode id must not resolve")
	}
	noRec, _ := ParseManifest(cloudManifest("credential_modes:\n" + modeB + "  - {id: other, label: other}\n"))
	if _, ok := PickCredentialMode(noRec.EffectiveCredentialModes(), ""); ok {
		t.Fatal("several modes with none recommended need an explicit choice")
	}
}
