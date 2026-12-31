package teamfile

import "testing"

func TestRoundTripAndHostileFiles(t *testing.T) {
	raw, err := Encode(File{Proxy: "http://proxy.corp:3128", PrivateHosts: []string{"git.corp:443"}, MemoryMiB: 4096})
	if err != nil {
		t.Fatal(err)
	}
	f, err := Decode(raw)
	if err != nil || f.MemoryMiB != 4096 || len(f.Summary()) != 3 {
		t.Fatalf("got %+v, %v", f, err)
	}
	for name, bad := range map[string]string{ //nolint:gosec // fake values that must be rejected
		"password":      `{"version":1,"proxy":"http://u:p@proxy.corp:3128"}`,
		"unknown field": `{"version":1,"shares":["/"]}`,
		"no port":       `{"version":1,"private_hosts":["git.corp"]}`,
		"bad cert":      `{"version":1,"company_ca":"hello"}`,
		"shell mirror":  `{"version":1,"download_mirror":"https://m.example/$(id|cat)"}`,
		"plain mirror":  `{"version":1,"download_mirror":"http://m.example"}`,
	} {
		if _, err := Decode([]byte(bad)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if CheckUnattended(raw, false, "") == nil {
		t.Error("--yes without a terminal needs a checksum")
	}
}
