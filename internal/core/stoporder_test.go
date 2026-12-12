package core

import (
	"fmt"
	"testing"

	"github.com/glincker/levelrail/internal/startorder"
)

func TestBasicStopStages(t *testing.T) {
	web, api, db := startorder.App("web"), startorder.App("api"), startorder.Database("db")
	graph := startorder.Graph{web: {api}, api: {db}}
	got := fmt.Sprint(Stops().StopStages([]startorder.Ref{db, api, web}, graph))
	if want := "[[app:web] [app:api] [database:db]]"; got != want {
		t.Fatalf("stages = %s, want %s", got, want)
	}
}
