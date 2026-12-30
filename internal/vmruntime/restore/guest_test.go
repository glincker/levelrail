package restore

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func fakeGuest(calls *[]string, failOn string, healthy, isolated error) Guest {
	run := func(ctx context.Context, argv ...string) ([]byte, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		line := strings.Join(argv, " ")
		*calls = append(*calls, line)
		switch {
		case failOn != "" && strings.Contains(line, failOn):
			return nil, errors.New("boom")
		case strings.HasPrefix(line, "df "):
			return []byte("Avail\n1000000\n"), nil
		}
		return nil, nil
	}
	return Guest{
		Run: run, User: run,
		Copy:       func(context.Context, string, string) error { return nil },
		Healthy:    func(context.Context) error { return healthy },
		Isolated:   func(context.Context) error { return isolated },
		FailClosed: func(context.Context) { *calls = append(*calls, "vm stopped") },
		Record: func(st *State) error {
			step := "cleared"
			if st != nil {
				step = st.Step
			}
			*calls = append(*calls, "record "+step)
			return nil
		},
		Root: "/r", DataDir: "/r/data", Unit: "u.service", UndoTimeout: time.Second,
	}
}

const undoMove = `mv -T -- "$2" "$1"`

func TestApplyLeavesTheVMAsItWas(t *testing.T) {
	for name, tc := range map[string]struct {
		failOn            string
		healthy, isolated error
		wantErr, wantUndo bool
	}{
		"success":         {},
		"unpack fails":    {failOn: "-xpf", wantErr: true},
		"swap fails":      {failOn: "mv -T -- /r/data", wantErr: true, wantUndo: true},
		"unhealthy":       {healthy: errors.New("no answer"), wantErr: true, wantUndo: true},
		"isolation fails": {isolated: errors.New("open"), wantErr: true, wantUndo: true},
	} {
		t.Run(name, func(t *testing.T) {
			var calls []string
			g := fakeGuest(&calls, tc.failOn, tc.healthy, tc.isolated)
			p, err := g.NewPlan(context.Background(), Staged{DataTar: "/h/d.tar", DataSize: 1}, "s")
			if err != nil {
				t.Fatal(err)
			}
			err = p.Apply(context.Background())
			all := strings.Join(calls, "\n")
			if (err != nil) != tc.wantErr || strings.Contains(all, undoMove) != tc.wantUndo {
				t.Fatalf("err %v\n%s", err, all)
			}
			stop := strings.Index(all, "systemctl stop")
			if tc.failOn == "-xpf" {
				if stop >= 0 {
					t.Fatal("the server was stopped before the upload was good")
				}
				return
			}
			if rec := strings.Index(all, "record holding"); rec < 0 || rec > stop {
				t.Fatal("the import must be recorded before the first stop")
			}
			if strings.LastIndex(all, "docker ps --all") < stop {
				t.Fatal("containers must be listed after the server stopped")
			}
			if !strings.Contains(all, "record cleared") {
				t.Fatalf("the record was not cleared\n%s", all)
			}
			if strings.Contains(all, "vm stopped") != (tc.isolated != nil) {
				t.Fatal("the VM is stopped exactly when isolation fails")
			}
			if tc.wantUndo && strings.LastIndex(all, "systemctl start u.service") < strings.Index(all, undoMove) {
				t.Fatal("the server must start again after the old data is back")
			}
		})
	}
}

func TestUndoRunsWithItsOwnTimeLimit(t *testing.T) {
	var calls []string
	g := fakeGuest(&calls, "", nil, nil)
	g.UndoTimeout = 200 * time.Millisecond
	g.Healthy = func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
	p, err := g.NewPlan(context.Background(), Staged{DataTar: "/h/d.tar", DataSize: 1}, "s")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Apply(context.Background()); err == nil || !strings.Contains(strings.Join(calls, "\n"), undoMove) {
		t.Fatalf("err %v\n%s", err, strings.Join(calls, "\n"))
	}
}

func TestUndoAfterAKilledImport(t *testing.T) {
	dir := t.TempDir()
	st := &State{Step: StepSwapping, Backup: "/var/lib/x/replaced-s", Stopped: []string{"app"},
		Targets: []StateTarget{{Label: "data", Live: "/var/lib/x/data"}, {Label: "v", Live: "/var/lib/docker/volumes/v/_data", Create: "v"}}}
	if err := SaveState(dir, st); err != nil {
		t.Fatal(err)
	}
	got, err := LoadState(dir)
	if err != nil || got == nil || got.Step != StepSwapping {
		t.Fatalf("got %+v, %v", got, err)
	}
	var calls []string
	g := fakeGuest(&calls, "", nil, nil)
	g.Root = "/var/lib/x"
	if err := g.Undo(context.Background(), *got); err != nil {
		t.Fatal(err)
	}
	all := strings.Join(calls, "\n")
	for _, want := range []string{undoMove, "docker volume rm v", "docker start app", "systemctl start u.service", "record cleared"} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q\n%s", want, all)
		}
	}
	if err := g.Keep(context.Background(), *got); err == nil {
		t.Error("a half swapped import cannot be kept")
	}
	got.Backup = "/etc"
	if err := g.Undo(context.Background(), *got); err == nil {
		t.Error("a tampered record must be refused")
	}
}

func killedImport() State {
	return State{Step: StepSwapping, Backup: "/var/lib/x/replaced-s", Stopped: []string{"app"}, Targets: []StateTarget{{Label: "data", Live: "/var/lib/x/data"}}}
}

func TestUndoIsNotCutOffAndKeepsItsRecord(t *testing.T) {
	for name, tc := range map[string]struct {
		failOn      string
		isolated    error
		wantCleared bool
		wantStopped bool
	}{
		"interrupted":     {wantCleared: true},
		"release fails":   {failOn: `rm -f -- "$1" && sync`},
		"server fails":    {failOn: "systemctl start"},
		"isolation fails": {isolated: errors.New("open"), wantCleared: true, wantStopped: true},
	} {
		t.Run(name, func(t *testing.T) {
			var calls []string
			g := fakeGuest(&calls, tc.failOn, nil, tc.isolated)
			g.Root = "/var/lib/x"
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			err := g.Undo(ctx, killedImport())
			all := strings.Join(calls, "\n")
			if (err == nil) != (tc.failOn == "" && tc.isolated == nil) {
				t.Fatalf("err %v\n%s", err, all)
			}
			if strings.Contains(all, "record cleared") != tc.wantCleared || strings.Contains(all, "vm stopped") != tc.wantStopped {
				t.Fatalf("%s", all)
			}
		})
	}
}

func TestFailedApplyKeepsTheRecordWhenTheServerStaysHeld(t *testing.T) {
	var calls []string
	g := fakeGuest(&calls, `rm -f -- "$1" && sync`, nil, nil)
	p, err := g.NewPlan(context.Background(), Staged{DataTar: "/h/d.tar", DataSize: 1}, "s")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Apply(context.Background()); err == nil || strings.Contains(strings.Join(calls, "\n"), "record cleared") {
		t.Fatalf("err %v\n%s", err, strings.Join(calls, "\n"))
	}
}
