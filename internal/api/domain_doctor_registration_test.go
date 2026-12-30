package api

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/dnszones"
	"github.com/glincker/levelrail/internal/domaindoctor"
)

type fakeExpiry struct {
	at time.Time
	ok bool
}

func (f fakeExpiry) Registrar(context.Context, string) (dnszones.RegistrarHint, bool) {
	return dnszones.RegistrarHint{}, false
}

func (f fakeExpiry) ExpirationReason(context.Context, string) (time.Time, error) {
	if !f.ok {
		return time.Time{}, errors.New("rdap: registry lookup: timeout")
	}
	return f.at, nil
}

func TestAddRegistrationCheck(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		src    fakeExpiry
		status string
		checks int
	}{
		"near":    {fakeExpiry{time.Now().Add(5 * 24 * time.Hour), true}, domaindoctor.StatusWarnings, 1},
		"far":     {fakeExpiry{time.Now().Add(400 * 24 * time.Hour), true}, domaindoctor.StatusHealthy, 1},
		"unknown": {fakeExpiry{}, domaindoctor.StatusHealthy, 1},
	} {
		rt := &Router{}
		rt.dnsNS.registrar = tc.src
		rep := domaindoctor.Report{Domain: "www.example.com", Status: domaindoctor.StatusHealthy}
		rt.addRegistrationCheck(t.Context(), &rep, nil)
		if rep.Status != tc.status || len(rep.Checks) != tc.checks {
			t.Errorf("%s: status %q checks %+v", name, rep.Status, rep.Checks)
		}
	}
}

func TestAddRegistrationCheckFailedLookup(t *testing.T) {
	t.Parallel()
	rt := &Router{}
	rt.dnsNS.registrar = fakeExpiry{}
	rep := domaindoctor.Report{Domain: "www.example.com", Status: domaindoctor.StatusHealthy}
	var emitted []domaindoctor.Check
	rt.addRegistrationCheck(t.Context(), &rep, func(c domaindoctor.Check) { emitted = append(emitted, c) })
	if len(emitted) != 1 {
		t.Fatalf("emitted %+v", emitted)
	}
	c := emitted[0]
	if c.State != domaindoctor.StateUnavailable || c.Cause != "" || c.Fix != nil ||
		!strings.Contains(c.Detail, "could not check registration date") || !strings.Contains(c.Detail, "timeout") {
		t.Errorf("check %+v", c)
	}
}
