package docker

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestIsProjectNamedVolume(t *testing.T) {
	tests := []struct {
		name string
		vol  string
		want bool
	}{
		{name: "app service volume", vol: "app-web-data", want: true},
		{name: "compose app volume", vol: "app-myapp-web-data", want: true},
		{name: "database data volume", vol: "db-main-data", want: true},
		{name: "database certs volume", vol: "db-main-certs", want: true},
		{name: "anonymous hex volume is not project-named", vol: anonID64, want: false},
		{name: "operator-created volume is not project-named", vol: "my-custom-volume", want: false},
		{name: "empty string is not project-named", vol: "", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isProjectNamedVolume(tt.vol); got != tt.want {
				t.Errorf("isProjectNamedVolume(%q) = %v, want %v", tt.vol, got, tt.want)
			}
		})
	}
}

func TestListNamedVolumes_InstanceOwnedNeedsAnExactLabel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/volumes"):
			_, _ = io.WriteString(w, `{"Volumes":[
				{"Name":"db-mine-data","Labels":{"`+testInstanceKey+`":"me"}},
				{"Name":"db-theirs-data","Labels":{"`+testInstanceKey+`":"other"}},
				{"Name":"db-bare-data"}]}`)
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			_, _ = io.WriteString(w, `[]`)
		default:
			_, _ = io.WriteString(w, `{}`)
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv("DOCKER_HOST", "tcp://"+strings.TrimPrefix(srv.URL, "http://"))
	list := func(opts ...ClientOption) []NamedVolume {
		t.Helper()
		c, err := NewClient(opts...)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		vols, err := c.ListNamedVolumes(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return vols
	}
	if got := list(WithInstanceLabel(testInstanceKey, "me")); len(got) != 1 || got[0].Name != "db-mine-data" || !got[0].InstanceOwned {
		t.Errorf("scoped list = %+v, want only db-mine-data, owned", got)
	}
	unscoped := list()
	if len(unscoped) != 3 {
		t.Errorf("unscoped list = %+v, want 3 volumes", unscoped)
	}
	for _, v := range unscoped {
		if v.InstanceOwned {
			t.Errorf("%s is owned without an instance label", v.Name)
		}
	}
}
