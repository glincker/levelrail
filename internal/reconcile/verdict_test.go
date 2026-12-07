package reconcile

import (
	"context"
	"testing"
	"time"
)

// A wake that lands before the controller saw the sleep leaves the Ready
// verdict unchanged, so its status is not rewritten. The engine must still
// say a pass begun after the wake found the app Ready.
func TestReadyPassAfterSeesUnchangedReadyVerdict(t *testing.T) {
	c := &countingController{name: "application/web"}
	st := &fakeStore{}
	e := NewEngine(testLogger(), c)
	e.SetStore(st)
	e.ReconcileAll(context.Background())
	wake := time.Now()
	if _, ok := e.ReadyPassAfter(c.name, wake); ok {
		t.Fatal("a pass from before the wake counted as after it")
	}
	writes := st.calls()
	e.ReconcileAll(context.Background())
	if st.calls() != writes {
		t.Fatalf("an unchanged Ready was rewritten (%d to %d writes); the test no longer covers the dedupe", writes, st.calls())
	}
	if _, ok := e.ReadyPassAfter(c.name, wake); !ok {
		t.Fatal("a Ready pass begun after the wake was not reported")
	}
}

func TestReadyPassAfterIgnoresNotReadyOrDiscardedPass(t *testing.T) {
	var l verdictLedger
	since := time.Now()
	l.record("a", since.Add(time.Millisecond), since.Add(2*time.Millisecond), false)
	if _, ok := l.readyAfter("a", since); ok {
		t.Fatal("a pass with no Ready verdict counted as ready")
	}
	l.record("a", since.Add(-time.Millisecond), since.Add(3*time.Millisecond), true)
	if _, ok := l.readyAfter("a", since); ok {
		t.Fatal("a pass begun before since counted")
	}
}
