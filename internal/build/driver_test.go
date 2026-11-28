package build

import "testing"

func TestDriverCacheIDKeepsBuildKitIDs(t *testing.T) {
	for _, id := range []string{"", "shared", "my-app", "app_2"} {
		for _, d := range []string{"", DriverBuildKit} {
			if got := DriverCacheID(d, id); got != id {
				t.Fatalf("DriverCacheID(%q,%q)=%q, want unchanged", d, id, got)
			}
		}
	}
	base := CacheConfig{RegistryRef: "reg.local/cache:x"}
	want := base.ForApp("my-app").RegistryRef
	if got := base.ForApp(DriverCacheID(DriverBuildKit, "my-app")).RegistryRef; got != want {
		t.Fatalf("registry ref changed: %q vs %q", got, want)
	}
	if DriverCacheID("other", "my-app") == "my-app" {
		t.Fatal("other drivers must not share ids")
	}
}

func TestClientIsDriverZero(t *testing.T) {
	info := (&Client{}).Describe()
	if info.Name != DriverBuildKit || !info.Capabilities.Cancel || !info.Capabilities.StageEvents {
		t.Fatalf("unexpected info %+v", info)
	}
}
