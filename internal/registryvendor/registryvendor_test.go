package registryvendor

import "testing"

func TestVendorsReturnsCopy(t *testing.T) {
	a := Vendors()
	if len(a) == 0 {
		t.Fatal("no vendors")
	}
	a[0].ID = "mutated"
	if b := Vendors(); b[0].ID == "mutated" {
		t.Fatal("Vendors must return a copy")
	}
}

func TestVendorsCatalogInvariants(t *testing.T) {
	seen := map[string]bool{}
	for _, v := range Vendors() {
		if v.ID == "" || v.Name == "" {
			t.Errorf("vendor missing id or name: %+v", v)
		}
		if seen[v.ID] {
			t.Errorf("duplicate id %q", v.ID)
		}
		seen[v.ID] = true
		if v.DefaultHost == "" && v.HostHint == "" {
			t.Errorf("vendor %q has neither DefaultHost nor HostHint", v.ID)
		}
	}
	if !seen[Generic] {
		t.Error("generic preset missing")
	}
}

func TestFind(t *testing.T) {
	cases := []struct {
		name         string
		id           string
		ok           bool
		host         string
		fixedUser    string
		lifetimeHour int
	}{
		{"dockerhub", "dockerhub", true, "docker.io", "", 0},
		{"ghcr", "ghcr", true, "ghcr.io", "", 0},
		{"ecr has fixed user and expiry", "ecr", true, "", "AWS", 12},
		{"gar fixed user", "gar", true, "", "_json_key", 0},
		{"generic", Generic, true, "", "", 0},
		{"unknown", "nope", false, "", "", 0},
		{"empty", "", false, "", "", 0},
		{"case sensitive", "DockerHub", false, "", "", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v, ok := Find(tc.id)
			if ok != tc.ok {
				t.Fatalf("Find(%q) ok = %v, want %v", tc.id, ok, tc.ok)
			}
			if !ok {
				if v.ID != "" {
					t.Errorf("expected zero Vendor, got %+v", v)
				}
				return
			}
			if v.ID != tc.id {
				t.Errorf("ID = %q, want %q", v.ID, tc.id)
			}
			if v.DefaultHost != tc.host {
				t.Errorf("DefaultHost = %q, want %q", v.DefaultHost, tc.host)
			}
			if v.FixedUsername != tc.fixedUser {
				t.Errorf("FixedUsername = %q, want %q", v.FixedUsername, tc.fixedUser)
			}
			if v.TokenLifetimeHours != tc.lifetimeHour {
				t.Errorf("TokenLifetimeHours = %d, want %d", v.TokenLifetimeHours, tc.lifetimeHour)
			}
		})
	}
}

func TestIsDockerHubHost(t *testing.T) {
	cases := []struct {
		host string
		want bool
	}{
		{"docker.io", true},
		{"index.docker.io", true},
		{"registry-1.docker.io", true},
		{"registry.hub.docker.com", true},
		{"hub.docker.com", true},
		{"DOCKER.IO", true},
		{"  docker.io  ", true},
		{"https://index.docker.io", true},
		{"http://docker.io", true},
		{"docker.io:443", true},
		{"https://registry-1.docker.io:443/v2/", true},
		{"docker.io/library/nginx", true},
		{"ghcr.io", false},
		{"", false},
		{"   ", false},
		{"notdocker.io", false},
		{"docker.io.evil.com", false},
		{"evil.com/docker.io", false},
		{"registry.example.com:5000", false},
		{"ftp://docker.io", false},
	}
	for _, tc := range cases {
		t.Run(tc.host, func(t *testing.T) {
			if got := IsDockerHubHost(tc.host); got != tc.want {
				t.Errorf("IsDockerHubHost(%q) = %v, want %v", tc.host, got, tc.want)
			}
		})
	}
}

func TestDockerHubDefaultHostIsDockerHub(t *testing.T) {
	v, ok := Find("dockerhub")
	if !ok || !IsDockerHubHost(v.DefaultHost) {
		t.Fatalf("dockerhub default host %q should be recognised", v.DefaultHost)
	}
}
