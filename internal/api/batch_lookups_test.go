package api

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type countingPolicies struct {
	PolicyStore
	batchCalls, rowCalls int
}

func (c *countingPolicies) ListPolicyIDsForPrincipals(_ context.Context, _ string, ids []string) (map[string][]string, error) {
	c.batchCalls++
	return map[string][]string{ids[0]: {"pol_1"}}, nil
}

func (c *countingPolicies) ListPoliciesForPrincipal(context.Context, string, string) ([]store.Policy, error) {
	c.rowCalls++
	return nil, nil
}

func TestAttachPrincipalPoliciesBatchesPerType(t *testing.T) {
	cp := &countingPolicies{}
	rt := &Router{policies: cp}
	all := []iamPrincipal{
		{Type: store.PrincipalTypeUser, ID: "u1", Policies: []string{}},
		{Type: store.PrincipalTypeUser, ID: "u2", Policies: []string{}},
		{Type: store.PrincipalTypeToken, ID: "t1", Policies: []string{}},
	}
	if err := rt.attachPrincipalPolicies(context.Background(), all); err != nil {
		t.Fatal(err)
	}
	if cp.rowCalls != 0 || cp.batchCalls != 2 {
		t.Fatalf("row calls %d batch calls %d, want 0 and 2", cp.rowCalls, cp.batchCalls)
	}
	if len(all[0].Policies) != 1 || all[0].Policies[0] != "pol_1" || len(all[1].Policies) != 0 {
		t.Fatalf("policies = %+v", all)
	}
}

type countingPipelines struct {
	PipelineStore
	batchCalls, rowCalls int
}

func (c *countingPipelines) ListPipelineJobsForRuns(_ context.Context, ids []string) (map[string][]store.PipelineJob, error) {
	c.batchCalls++
	return map[string][]store.PipelineJob{ids[0]: {{ID: "j"}}}, nil
}

func (c *countingPipelines) ListPipelineJobs(context.Context, string) ([]store.PipelineJob, error) {
	c.rowCalls++
	return nil, nil
}

func TestPipelineJobsForRowsOneBatchedCall(t *testing.T) {
	cp := &countingPipelines{}
	rt := &Router{pipelineStore: cp}
	rows := []store.PipelineRunRow{{ID: "r1"}, {ID: "r2"}, {ID: "r3"}}
	got, err := rt.pipelineJobsForRows(context.Background(), rows)
	if err != nil {
		t.Fatal(err)
	}
	if cp.batchCalls != 1 || cp.rowCalls != 0 || len(got["r1"]) != 1 {
		t.Fatalf("batch %d row %d got %+v", cp.batchCalls, cp.rowCalls, got)
	}
}

type countingAIControl struct {
	AIControlStore
	batchCalls, rowCalls int
}

func (c *countingAIControl) EnvironmentRefsOfApps(_ context.Context, names []string) (map[string]*store.EnvironmentRef, error) {
	c.batchCalls++
	return map[string]*store.EnvironmentRef{names[0]: {Kind: agentProductionEnvKind}}, nil
}

func (c *countingAIControl) EnvironmentOfApp(context.Context, string) (*store.EnvironmentRef, error) {
	c.rowCalls++
	return nil, nil
}

func TestAgentAppEnvironmentKindsOneBatchedCall(t *testing.T) {
	ai := &countingAIControl{}
	rt := &Router{aiControl: ai}
	apps := []appListResource{{appResource: appResource{Name: "a"}}, {appResource: appResource{Name: "b"}}}
	kinds, err := rt.agentAppEnvironmentKinds(context.Background(), apps)
	if err != nil {
		t.Fatal(err)
	}
	if ai.batchCalls != 1 || ai.rowCalls != 0 || kinds["a"] != agentProductionEnvKind || kinds["b"] != aiControlKindCustom {
		t.Fatalf("batch %d row %d kinds %v", ai.batchCalls, ai.rowCalls, kinds)
	}
}
