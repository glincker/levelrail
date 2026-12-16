package platformimport

import (
	"context"
	"testing"
)

func TestDokkuEnvSourceReadsPort(t *testing.T) {
	d, err := DokkuEnvSource{AppName: "web", Data: "PORT='5000'\nFOO=bar\n"}.Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if d.Apps[0].Port != 5000 {
		t.Fatalf("port = %d, want 5000", d.Apps[0].Port)
	}
}
