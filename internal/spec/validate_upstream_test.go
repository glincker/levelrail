package spec

import "testing"

func TestValidateUpstream(t *testing.T) {
	for _, tc := range []struct {
		svc Service
		ok  bool
	}{
		{Service{}, true},
		{Service{UpstreamProtocol: "h2c", MaxInFlight: 10}, true},
		{Service{UpstreamProtocol: "grpc"}, false},
		{Service{MaxInFlight: -1}, false},
	} {
		if err := tc.svc.validateUpstream("web"); (err == nil) != tc.ok {
			t.Errorf("validateUpstream(%q, %d) = %v", tc.svc.UpstreamProtocol, tc.svc.MaxInFlight, err)
		}
	}
}
