package wire

import (
	"reflect"
	"testing"

	"google.golang.org/protobuf/proto"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/coreapi/corev1"
)

func sampleRequest() api.PlaceRequest {
	return api.PlaceRequest{
		Candidates: []api.Candidate{{
			NodeID: "n1", Name: "a", Labels: map[string]string{"z": "1"}, Schedulable: true, Online: true, Load: 3, Arch: "arm64",
			Capacity:  api.PlaceCapacity{CPUMilli: api.PlaceAmount{Value: 4000, Known: true}, DiskFreeBytes: api.PlaceAmount{Value: 9}},
			Requested: api.PlaceResources{CPUMilli: 1, MemoryBytes: 2, DiskBytes: 3},
			Taints:    []api.PlaceTaint{{Key: "k", Value: "v", Effect: "NoSchedule"}},
			Workloads: []api.LabelSet{{Labels: map[string]string{"app": "x"}}},
		}},
		Selector: map[string]string{"region": "eu"}, Exclude: "n0", Prefer: "n1",
		Needs:       api.PlaceResources{CPUMilli: 100, MemoryBytes: 200},
		Policy:      api.PlacePolicy{CPUOvercommitPercent: 150, RejectUnknown: true, ScoreMode: "spread"},
		Peers:       []string{"n2"},
		ImageArchs:  []string{"arm64", "amd64"},
		Tolerations: []api.PlaceToleration{{Key: "k", Operator: "Equal", Value: "v", Effect: "NoSchedule"}},
		Affinity: api.PlaceAffinity{
			NodeRequired:  []api.PlaceTerm{{Key: "k", Op: "In", Values: []string{"a"}}},
			NodePreferred: []api.PlaceWeightedTerm{{Weight: 5, Term: api.PlaceTerm{Key: "p", Op: "Exists"}}},
			Together:      []api.PlaceWorkloadTerm{{Match: []api.PlaceTerm{{Key: "app", Op: "In", Values: []string{"x"}}}, Topology: "zone", Weight: 2}},
		},
	}
}

func TestPlaceRequestRoundTripThroughBytes(t *testing.T) {
	in := sampleRequest()
	raw, err := proto.Marshal(ToPlaceRequest(in))
	if err != nil {
		t.Fatal(err)
	}
	var back = ToPlaceRequest(api.PlaceRequest{})
	if err := proto.Unmarshal(raw, back); err != nil {
		t.Fatal(err)
	}
	if got := FromPlaceRequest(back); !reflect.DeepEqual(got, in) {
		t.Fatalf("round trip mismatch:\n%+v\n%+v", got, in)
	}
}

func TestDiagnosisRoundTrip(t *testing.T) {
	in := api.Diagnosis{
		Causes: []string{"oom"}, Explanation: "e", Suggestion: "s", Confidence: "high",
		Signals: []api.DiagSignal{{Source: "log", Excerpt: "killed"}},
		CauseList: []api.DiagCause{{Code: "oom", Title: "t", Evidence: []api.DiagSignal{{Source: "x"}},
			Fixes: []api.DiagFix{{N: 1, Label: "l", Changes: []api.DiagChange{{Field: "memory", From: "1", To: "2", NeedsInput: true}}, Redeploy: true}}}},
	}
	if got := FromDiagnosis(ToDiagnosis(in)); !reflect.DeepEqual(got, in) {
		t.Fatalf("mismatch: %+v", got)
	}
	input := api.DiagnoseInput{
		ResourceID: "r", LogTail: []string{"a"}, Attempt: &api.DiagAttempt{Status: "failed"},
		Conditions: []api.DiagCondition{{Type: "Ready"}}, Crashloop: &api.DiagCrashloop{Firing: true, RestartCount: 4},
		Observed: api.DiagFacts{Port: 80, OOMFactor: 1.5, ListeningPorts: []int{80, 81}, EnvKeys: []string{"A"}},
	}
	if got := FromDiagnoseInput(ToDiagnoseInput(input)); !reflect.DeepEqual(got, input) {
		t.Fatalf("input mismatch: %+v", got)
	}
	if got := FromDiagnoseInput(ToDiagnoseInput(api.DiagnoseInput{})); got.Attempt != nil || got.Crashloop != nil {
		t.Fatal("nil pointers must stay nil")
	}
}

func TestFailoverAndTrustRoundTrip(t *testing.T) {
	step := api.DrainStep{Kind: "app", Name: "a", Target: "n2", Reason: "r", Pick: api.Pick{NodeID: "n2", Warnings: []string{"w"}, Considered: []api.Evaluation{{NodeID: "n2", Eligible: true, HeadroomPermille: 40, Dimensions: []api.PlaceDimension{{Name: "cpu", Need: 1}}}}}}
	plan := api.DrainPlan{Order: []string{"a"}, Steps: []api.DrainStep{step}}
	if got := FromDrainPlan(ToDrainPlan(plan)); !reflect.DeepEqual(got, plan) {
		t.Fatalf("drain mismatch: %+v", got)
	}
	f := api.EnrollFacts{Kind: "node", Fingerprint: "fp", Labels: map[string]string{"a": "b"}, NodeName: "n"}
	if got := FromEnrollFacts(ToEnrollFacts(f)); !reflect.DeepEqual(got, f) {
		t.Fatalf("enroll mismatch: %+v", got)
	}
	s := api.ScaleInRequest{IdleThresholdMin: 30, Facts: []api.ScaleInNode{{ID: "n", IdleMin: 9, MonthlyPrice: 4.5}}}
	if got := FromScaleInRequest(ToScaleInRequest(s)); !reflect.DeepEqual(got, s) {
		t.Fatalf("scale-in mismatch: %+v", got)
	}
}

func TestEvacRequestRoundTripWithContract11Fields(t *testing.T) {
	in := api.EvacRequest{
		NodeID: "n1",
		Resources: []api.EvacResource{
			{Kind: "app", Name: "web", Priority: 7, Needs: api.PlaceResources{CPUMilli: 250, MemoryBytes: 1 << 28}},
			{Kind: "app", Name: "job", Volumes: []string{"v"}},
		},
		Targets: sampleRequest().Candidates,
		Policy:  api.PlacePolicy{MemoryOvercommitPercent: 120},
	}
	raw, err := proto.Marshal(ToEvacRequest(in))
	if err != nil {
		t.Fatal(err)
	}
	back := ToEvacRequest(api.EvacRequest{})
	if err := proto.Unmarshal(raw, back); err != nil {
		t.Fatal(err)
	}
	if out := FromEvacRequest(back); !reflect.DeepEqual(in, out) {
		t.Fatalf("round trip changed the request:\n in %+v\nout %+v", in, out)
	}
}

// A 1.0 engine never sets the new fields: they read back as absent, not as an error.
func TestEvacRequestFromProtocol10SenderHasNoNewFields(t *testing.T) {
	old := &corev1.EvacRequest{NodeId: "n1", Resources: []*corev1.EvacResource{{Kind: "app", Name: "web"}}}
	raw, err := proto.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	var p corev1.EvacRequest
	if err := proto.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	got := FromEvacRequest(&p)
	if len(got.Targets) != 0 || got.Policy != (api.PlacePolicy{}) || got.Resources[0].Priority != 0 || got.Resources[0].Needs != (api.PlaceResources{}) {
		t.Fatalf("new fields should be absent: %+v", got)
	}
}

func TestDrainPlanOrderAndReasonsRoundTrip(t *testing.T) {
	in := api.DrainPlan{Order: []string{"app/a", "app/b"}, Reasons: []string{"placed on n2", "no node has room"},
		Steps: []api.DrainStep{{Kind: "app", Name: "a", Target: "n2"}, {Kind: "app", Name: "b", Blocked: true}}}
	if out := FromDrainPlan(ToDrainPlan(in)); !reflect.DeepEqual(in, out) {
		t.Fatalf("got %+v", out)
	}
}

func TestSpreadWeightsKeepPresence(t *testing.T) {
	zero := 0
	in := api.PlacePolicy{RegionSpreadWeight: &zero}
	if out := FromPlacePolicy(ToPlacePolicy(in)); !reflect.DeepEqual(in, out) {
		t.Fatalf("got %+v", out)
	}
}
