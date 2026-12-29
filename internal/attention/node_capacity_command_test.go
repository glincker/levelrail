package attention

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestNodeCapacityCommandTakesTheNodeID(t *testing.T) {
	tests := []struct{ name, subject, id, want string }{
		{"control plane", "local", "local", "nodes capacity local"},
		{"remote node", "web-1", "nd_1", "nodes capacity nd_1"},
		{"no id param", "web-1", "", "nodes capacity web-1"},
	}
	for _, tt := range tests {
		got := FeedCommand(apiclient.AttentionFeedItem{Kind: KindNodeCapacity, Subject: tt.subject, Params: map[string]string{"node_id": tt.id}})
		if !strings.HasSuffix(got, tt.want) {
			t.Errorf("%s: command = %q, want it to end with %q", tt.name, got, tt.want)
		}
	}
}
