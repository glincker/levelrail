package spec

import "fmt"

// MaxInFlightCeiling is the highest per replica request cap accepted.
const MaxInFlightCeiling = 1_000_000

func (s Service) validateUpstream(name string) error {
	// ref: dadce497152f
	switch s.UpstreamProtocol {
	case "", "http", "h2c":
	default:
		return fmt.Errorf("spec: service %q: upstreamProtocol: %q is not http or h2c", name, s.UpstreamProtocol)
	}
	if s.MaxInFlight < 0 || s.MaxInFlight > MaxInFlightCeiling {
		return fmt.Errorf("spec: service %q: maxInFlight: must be between 1 and %d", name, MaxInFlightCeiling)
	}
	return nil
}
