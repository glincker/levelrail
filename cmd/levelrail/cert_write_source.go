package main

import (
	"context"

	"github.com/glincker/levelrail/internal/alerting"
	ingressdriver "github.com/glincker/levelrail/internal/ingress"
)

// certWriteSource adapts the ingress write tracker to the alerting source.
type certWriteSource struct {
	health *ingressdriver.CertWriteHealth
}

func (s certWriteSource) CertWriteFailures(context.Context) ([]alerting.CertWriteFailure, error) {
	rows := s.health.Failures()
	out := make([]alerting.CertWriteFailure, 0, len(rows))
	for _, r := range rows {
		out = append(out, alerting.CertWriteFailure{Domain: r.Domain, Class: r.Class})
	}
	return out, nil
}
