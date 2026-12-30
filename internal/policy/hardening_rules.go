package policy

// EgressAllowlist is the one restricting egress mode. "" is unrestricted.
const EgressAllowlist = "allowlist"

func evalReadOnlyRoot(s Subject) []Violation {
	// ref: 238af9acf12d
	if s.ReadOnlyRootfs == nil || *s.ReadOnlyRootfs {
		return nil
	}
	return []Violation{{Code: CodeReadOnlyRootRequired,
		Message:    "the root filesystem of the container is writable",
		NextAction: "Turn on the read-only root for the app and keep written paths on tmpfs or volumes."}}
}

// evalEgress is satisfied by an allowlist only.
func evalEgress(s Subject) []Violation {
	if s.EgressMode == nil || *s.EgressMode == EgressAllowlist {
		return nil
	}
	return []Violation{{Code: CodeEgressUnrestricted,
		Message:    "outbound traffic of the app is not restricted",
		NextAction: "Set an egress allowlist for the app, the egress report lists what it connects to."}}
}
