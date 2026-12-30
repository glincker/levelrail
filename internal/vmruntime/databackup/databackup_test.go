package databackup

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func fakeGuest(calls *[]string) Runner {
	replies := map[string]string{
		"docker volume ls --quiet": "data nfs",
		"docker volume inspect data nfs": `[{"Name":"data","Driver":"local","Mountpoint":"/v/data"},
			{"Name":"nfs","Driver":"local","Options":{"type":"nfs"}}]`,
		"du -sb -- /v/data":       "1000\t/v/data",
		"docker ps --all --quiet": "a b",
		"docker inspect a b": `[{"Name":"/db-main","State":{"Running":true}},
			{"Name":"/web","State":{"Running":true},"Mounts":[{"Type":"bind","Source":"/srv"}]}]`,
	}
	return func(_ context.Context, argv ...string) ([]byte, error) {
		call := strings.Join(argv, " ")
		*calls = append(*calls, call)
		return []byte(replies[call]), nil
	}
}

func TestListAndSpace(t *testing.T) {
	var calls []string
	inv, err := List(context.Background(), fakeGuest(&calls))
	if err != nil {
		t.Fatal(err)
	}
	if inv.Total() != 1000 || len(inv.Volumes) != 1 || len(inv.LeftOut) != 3 {
		t.Fatalf("inventory = %+v", inv)
	}
	if inv.CheckSpace(1099, Options{SpaceMarginPercent: 10}) == nil || inv.CheckSpace(1100, Options{SpaceMarginPercent: 10}) != nil {
		t.Fatal("margin not applied")
	}
}

func TestCopyRestartsInReverseOrderAfterAnError(t *testing.T) {
	var calls []string
	run := fakeGuest(&calls)
	ctx, cancel := context.WithCancel(context.Background())
	inv, err := List(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	calls = nil
	gone := errors.New("volume vanished")
	resumed := false
	p := Plan{
		Run:     run,
		Pause:   func(context.Context) error { return nil },
		Resume:  func(rctx context.Context) error { resumed = true; return rctx.Err() },
		Store:   func(context.Context, Volume) error { cancel(); return gone },
		Options: Options{RestartTimeout: defaultRestartTimeout},
	}
	if err := p.Copy(ctx, inv); !errors.Is(err, gone) {
		t.Fatalf("err = %v", err)
	}
	want := []string{"docker stop web", "docker stop db-main", "docker start db-main", "docker start web"}
	if !slices.Equal(calls, want) || !resumed {
		t.Fatalf("calls = %v, resumed %v", calls, resumed)
	}
}
