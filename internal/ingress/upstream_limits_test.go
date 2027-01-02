package ingress

import (
	"reflect"
	"testing"
)

func TestApplyUpstreamLimits(t *testing.T) {
	plain := NewReverseProxyHandler("a:1")
	applyUpstreamLimits(&plain, "", 0)
	if plain.Transport != nil || plain.Upstreams[0].MaxRequests != 0 {
		t.Errorf("defaults changed the handler: %+v", plain)
	}

	rp := NewReverseProxyHandler("a:1")
	applyUpstreamLimits(&rp, ProtocolH2C, 5)
	if rp.Transport == nil || !reflect.DeepEqual(rp.Transport.Versions, []string{"h2c", "2"}) {
		t.Errorf("transport = %+v, want h2c", rp.Transport)
	}
	if rp.Upstreams[0].MaxRequests != 5 {
		t.Errorf("max_requests = %d, want 5", rp.Upstreams[0].MaxRequests)
	}
}
