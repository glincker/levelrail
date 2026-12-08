package connprofile

import (
	"strings"
	"testing"
)

func TestProfileRejectsSecretShapedFields(t *testing.T) {
	cases := map[string]func(p *Profile){
		"pem in label":    func(p *Profile) { p.Labels = map[string]string{"k": "-----BEGIN OPENSSH PRIVATE KEY-----"} },
		"password assign": func(p *Profile) { p.Labels = map[string]string{"note": "password=hunter2"} },
		"long base64":     func(p *Profile) { p.CredentialName = "a" + strings.Repeat("Ab1+", 12) },
		"long hex":        func(p *Profile) { p.AccountID = strings.Repeat("ab12", 10) },
		"vendor token":    func(p *Profile) { p.Labels = map[string]string{"x": "ghp_" + strings.Repeat("a1", 12)} },
	}
	for name, mut := range cases {
		p := Profile{Name: "web-1", Host: "203.0.113.9", Provider: ProviderHostinger, AccountID: "acc1", MachineID: "123", CredentialName: "hostinger-main"}
		mut(&p)
		if err := p.Validate(); err == nil {
			t.Errorf("%s: want a rejection", name)
		}
	}
	ok := Profile{Name: "web-1", Host: "203.0.113.9", Provider: ProviderHostinger, AccountID: "acc1", MachineID: "123", CredentialName: "hostinger-main"}
	ok.HostKey = "SHA256:" + strings.Repeat("A", 43)
	ok.MachineID = "ocid1.instance.oc1.phx." + strings.Repeat("a", 60)
	ok.Provider = ProviderOracle
	if err := ok.Validate(); err != nil {
		t.Fatalf("a fingerprint and an OCID are not secrets: %v", err)
	}
}
