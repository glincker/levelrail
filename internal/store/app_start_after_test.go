package store

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/glincker/levelrail/internal/startorder"
)

func TestStartAfter(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	for _, name := range []string{"web", "api"} {
		if err := db.SaveDesiredService(ctx, DesiredService{Name: name, Image: "nginx"}); err != nil {
			t.Fatal(err)
		}
	}
	want := []startorder.Ref{startorder.App("api"), startorder.Database("main")}
	if err := db.SetStartAfter(ctx, "web", want); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetStartAfter(ctx, "web")
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("GetStartAfter = %v, %v, want %v", got, err, want)
	}
	err = db.SetStartAfter(ctx, "api", []startorder.Ref{startorder.App("web")})
	if !errors.Is(err, startorder.ErrCycle) {
		t.Fatalf("cycle = %v, want ErrCycle", err)
	}
	if err := db.SetStartAfter(ctx, "web", []startorder.Ref{startorder.App("web")}); !errors.Is(err, startorder.ErrCycle) {
		t.Fatalf("self reference = %v, want ErrCycle", err)
	}
	if err := db.DeleteDesiredService(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if got, err := db.GetStartAfter(ctx, "web"); err != nil || got != nil {
		t.Fatalf("after delete = %v, %v, want none", got, err)
	}
}
