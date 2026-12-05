package iac

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/spec"
	"gopkg.in/yaml.v3"
)

func TestCheckSupportedService_RejectsContexts(t *testing.T) {
	svc := spec.Service{Build: spec.Build{Type: spec.BuildImage}, Contexts: map[string]spec.ContextConfig{"deploy-preview": {Replicas: 2}}}
	s := &issueSink{d: &Document{Root: &yaml.Node{}}}
	checkSupportedService(&svc, s)
	if len(s.issues) != 1 || !strings.Contains(s.issues[0].Message, "contexts") {
		t.Fatalf("issues = %+v", s.issues)
	}
}
