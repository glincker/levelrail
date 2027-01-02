package ingress

// ProtocolH2C is cleartext HTTP/2 toward an app's replicas, as gRPC servers without TLS need.
const ProtocolH2C = "h2c"

// applyUpstreamLimits sets the app's upstream protocol and per replica request cap.
// Caddy answers 503 once every replica is at its cap.
func applyUpstreamLimits(rp *ReverseProxyHandler, protocol string, maxInFlight int) {
	// ref: 870da598d8ca
	if protocol == ProtocolH2C && (rp.Transport == nil || rp.Transport.TLS == nil) {
		t := HTTPTransport{Protocol: "http"}
		if rp.Transport != nil {
			t = *rp.Transport
		}
		t.Versions = []string{"h2c", "2"}
		rp.Transport = &t
	}
	if maxInFlight > 0 {
		for i := range rp.Upstreams {
			rp.Upstreams[i].MaxRequests = maxInFlight
		}
	}
}
