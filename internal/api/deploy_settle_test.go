package api

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

type settleNudger struct {
	forgotten []string
	nudges    int
}

func (n *settleNudger) Nudge()                   { n.nudges++ }
func (n *settleNudger) ForgetStatus(name string) { n.forgotten = append(n.forgotten, name) }

// An unchanged commit leaves the status verdict identical, so a finished build
// must force a rewrite or the deploy reads as rolling out until a full resync.
func TestSuccessfulBuildAttemptSettlesRollout(t *testing.T) {
	db := openTestDB(t)
	nudger := &settleNudger{}
	rt := NewRouter(discardLogger(), testBrand(), db, WithReconcileNudger(nudger))
	run := func(deployErr error) {
		_, _, finish, _ := rt.beginBuildDeployAttempt(context.Background(),
			deploy.Request{ServiceName: "web", ImageRepo: "web"}, store.DesiredService{}, "git", "")
		finish(deployErr)
	}

	run(errors.New("build failed"))
	if len(nudger.forgotten) != 0 {
		t.Fatalf("a failed build forgot status: %v", nudger.forgotten)
	}
	run(nil)
	if !slices.Contains(nudger.forgotten, application.ControllerName("web")) || nudger.nudges == 0 {
		t.Fatalf("forgotten = %v, nudges = %d", nudger.forgotten, nudger.nudges)
	}
}
