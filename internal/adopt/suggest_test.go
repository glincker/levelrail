package adopt

import (
	"testing"

	"github.com/glincker/levelrail/internal/docker"
)

func TestSuggest(t *testing.T) {
	port := []docker.HostPort{{ContainerPort: 80, Protocol: "tcp", HostPort: 18000}}
	sock := []docker.HostMount{{Type: "bind", Source: "/var/run/docker.sock", Target: "/var/run/docker.sock"}}
	cases := []struct {
		host   docker.HostContainer
		choice Choice
		reason string
	}{
		{docker.HostContainer{Image: "nginx:1", State: "running", Ports: port}, ChoiceManage, "web_app"},
		{docker.HostContainer{Image: "nginx:1", State: "exited", Ports: port}, ChoiceIgnore, "not_running"},
		{docker.HostContainer{Image: "postgres:16", State: "running"}, ChoiceWatch, "database_data"},
		{docker.HostContainer{Image: "busybox:1", State: "running"}, ChoiceWatch, "no_ports"},
		{docker.HostContainer{Image: "busybox:1", State: "running", AutoRemove: true}, ChoiceIgnore, "one_off"},
		{docker.HostContainer{Image: "agent:1", State: "running", Mounts: sock}, ChoiceWatch, "host_tool"},
		{docker.HostContainer{Image: "nginx:1", State: "running", Ports: port, OtherPlatform: "other"}, ChoiceWatch, "other_platform"},
		{docker.HostContainer{Image: "web:1", State: "running", ComposeProject: "shop"}, ChoiceManage, "compose_project"},
	}
	for _, tc := range cases {
		tc.host.Name = "c"
		got := Build([]docker.HostContainer{tc.host}).Candidates[0]
		if got.Suggestion != tc.choice || got.SuggestionReason != tc.reason {
			t.Errorf("%+v: got %s/%s, want %s/%s", tc.host, got.Suggestion, got.SuggestionReason, tc.choice, tc.reason)
		}
	}
}
