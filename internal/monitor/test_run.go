package monitor

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// testMaxDuration bounds one test run; an api monitor would otherwise get its whole interval.
const testMaxDuration = time.Minute

// TestResult is one unrecorded run of a definition. Locations is set only when it runs from nodes.
type TestResult struct {
	Result
	Locations []LocationResult
}

// Test runs a definition once under the checks Create applies, storing nothing. Redirects are never
// followed, and loopback, link-local and metadata targets are refused even with the private opt-in.
func (s *Service) Test(ctx context.Context, in CreateInput) (TestResult, error) {
	// ref: efc2203fbfd1
	m := in.Monitor
	if m.Kind == KindHeartbeat {
		return TestResult{}, errInvalidf("a heartbeat monitor waits for pings and cannot be tested")
	}
	if m.Name == "" {
		m.Name = "test"
	}
	m.Spec.FollowRedirects = false
	headers, names, err := s.canonicalHeaders(in.Headers)
	if err != nil {
		return TestResult{}, err
	}
	m.Spec.HeaderNames = names
	if m.Kind == KindAPI {
		if len(in.Headers) > 0 {
			return TestResult{}, errInvalidf("an api monitor takes headers on its steps")
		}
		m.Spec.Steps = append([]Step(nil), m.Spec.Steps...)
		if headers, err = s.stepValues(ctx, m.Spec.Steps, in.Steps, Monitor{}); err != nil {
			return TestResult{}, err
		}
	}
	if m, err = s.admit(ctx, m); err != nil {
		return TestResult{}, err
	}
	if err := checkStepRefs(m.Spec.Steps, headers); err != nil {
		return TestResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, testMaxDuration)
	defer cancel()
	checker := NewNodeChecker(s.cfg)
	locations := s.canonicalLocations(m.Locations())
	if !usesNodes(locations) {
		return TestResult{Result: checker.Check(ctx, m, headers)}, nil
	}
	rows := make([]LocationResult, len(locations))
	var wg sync.WaitGroup
	for i, l := range locations {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if l != Location {
				rows[i] = s.probeLocation(ctx, m, l, headers)
				return
			}
			r := checker.Check(ctx, m, headers)
			rows[i] = LocationResult{Location: l, Status: answerStatus(r), LatencyMS: r.LatencyMS, Code: r.Code, Reason: shortReason(r.Reason)}
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return TestResult{}, fmt.Errorf("monitors: test run: %w", err)
	}
	state := judge(rows, len(locations))
	res := verdictResult(m, s.now().Unix(), state, rows)
	res.OK = state == StateUp
	return TestResult{Result: res, Locations: rows}, nil
}
