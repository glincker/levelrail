package spec

import (
	"fmt"
	"strconv"
)

// memoryBytes parses the "512Mi" or "1Gi" shape the schema allows.
func memoryBytes(s string) (int64, error) {
	digits := 0
	for digits < len(s) && s[digits] >= '0' && s[digits] <= '9' {
		digits++
	}
	n, err := strconv.ParseInt(s[:digits], 10, 64)
	if err != nil || digits == len(s) {
		return 0, fmt.Errorf("invalid memory value %q, want a number followed by Mi or Gi", s)
	}
	switch s[digits:] {
	case "Mi":
		return n << 20, nil
	case "Gi":
		return n << 30, nil
	}
	return 0, fmt.Errorf("invalid memory value %q, want a number followed by Mi or Gi", s)
}

// validateRequests keeps a request at or under its limit, so reserved
// capacity can never exceed what the container may use.
func (svc Service) validateRequests(name string) error {
	r := svc.Resources
	if r == nil || r.Requests == nil {
		return nil
	}
	req := r.Requests
	if req.CPU < 0 {
		return fmt.Errorf("spec: service %q: resources.requests.cpu must not be negative", name)
	}
	if req.CPU > 0 && r.CPU > 0 && req.CPU > r.CPU {
		return fmt.Errorf("spec: service %q: resources.requests.cpu (%g) is above resources.cpu (%g)", name, req.CPU, r.CPU)
	}
	if req.Memory == "" {
		return nil
	}
	want, err := memoryBytes(req.Memory)
	if err != nil {
		return fmt.Errorf("spec: service %q: resources.requests.memory: %w", name, err)
	}
	if r.Memory == "" {
		return nil
	}
	limit, err := memoryBytes(r.Memory)
	if err != nil {
		return fmt.Errorf("spec: service %q: resources.memory: %w", name, err)
	}
	if want > limit {
		return fmt.Errorf("spec: service %q: resources.requests.memory (%s) is above resources.memory (%s)", name, req.Memory, r.Memory)
	}
	return nil
}
