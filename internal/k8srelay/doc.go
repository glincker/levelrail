// Package k8srelay is the in-cluster side of the Kubernetes relay: it decides
// which API requests may reach the API server, validates workload bodies,
// filters responses and enforces limits. It does no network setup of its own.
package k8srelay

import "fmt"

// DenyError is returned for every refusal; Rule is a short stable code that
// callers may surface without echoing request content.
type DenyError struct{ Rule string }

func (e *DenyError) Error() string { return "relay_denied:" + e.Rule }

func deny(rule string) error { return &DenyError{Rule: rule} }

func denyf(format string, a ...any) error { return &DenyError{Rule: fmt.Sprintf(format, a...)} }
