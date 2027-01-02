package deploy

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type refusingResolvedPolicy struct{ err error }

func (h refusingResolvedPolicy) AdmitResolvedImage(context.Context, store.DesiredService) error {
	return h.err
}

func TestImageTriggerResolvedRefusalRecordsAutomaticAttempt(t *testing.T) {
	refused := errors.New("license refused")
	for name, automatic := range map[string]bool{"automatic": true, "requested by a person": false} {
		t.Run(name, func(t *testing.T) {
			st := &fakeImageDeployStore{}
			trigger := ImageTrigger{Store: st, Policy: refusingResolvedPolicy{refused}, Automatic: automatic}
			_, err := trigger.Deploy(context.Background(), store.DesiredService{Name: "web", Image: "web:v1"}, "web:v2")
			if !errors.Is(err, refused) {
				t.Fatalf("Deploy() error = %v, want the refusal", err)
			}
			want := 0
			if automatic {
				want = 1
			}
			if len(st.saved) != 0 || len(st.attempts) != want || len(st.finished) != want {
				t.Errorf("saved %d, attempts %d, finished %d, want 0, %d, %d", len(st.saved), len(st.attempts), len(st.finished), want, want)
			}
		})
	}
}

type unresolvedMarks struct {
	judgedReplicas
	marks []bool
}

func (j *unresolvedMarks) AdmitDeployPolicy(ctx context.Context, _ store.DesiredService, _ string) error {
	j.marks = append(j.marks, ImageUnresolved(ctx))
	return nil
}

// A rule about content must wait for the second judgement, so only the first one is marked.
func TestPipelineImageDeployMarksFirstJudgementUnresolved(t *testing.T) {
	judge := &unresolvedMarks{}
	p := New(&fakeBuilder{}, &fakeServiceStore{})
	p.SetPolicyAdmitter(judge)
	if _, err := p.Deploy(context.Background(), Request{ServiceName: "web", Service: imageService()}, nil); err != nil {
		t.Fatalf("Deploy() error = %v", err)
	}
	if !slices.Equal(judge.marks, []bool{true, false}) {
		t.Errorf("unresolved marks = %v, want [true false]", judge.marks)
	}
}
