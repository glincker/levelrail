package main

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestErrorWhyNextStep(t *testing.T) {
	live := &apiclient.ErrorSuspectDeploy{DeployID: "dep-2", Live: true}
	prev := &apiclient.ErrorSuspectDeploy{DeployID: "dep-1"}
	sameCommit := []apiclient.ErrorSuspectNote{{Code: "same_commit"}}
	tests := []struct {
		name string
		in   apiclient.ErrorSuspects
		want string
	}{
		{"env", apiclient.ErrorSuspects{Deploy: live, Previous: prev, Notes: sameCommit}, "lr apps env list web"},
		{"rollback", apiclient.ErrorSuspects{Deploy: live, Previous: prev}, "lr apps deploys rollback-to web dep-1"},
		{"no previous deploy", apiclient.ErrorSuspects{Deploy: live}, "lr apps logs web"},
		{"superseded deploy", apiclient.ErrorSuspects{Deploy: prev, Previous: prev}, "lr apps logs web"},
		{"unknown", apiclient.ErrorSuspects{}, "lr apps logs web"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := errorWhyNextStep("lr", "web", tc.in); !strings.HasSuffix(got, tc.want) {
				t.Errorf("errorWhyNextStep = %q, want suffix %q", got, tc.want)
			}
		})
	}
}
