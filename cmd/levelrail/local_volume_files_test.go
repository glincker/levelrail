package main

import (
	"testing"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/docker"
)

func TestExecNodeTransportLocalBrowsesVolumes(t *testing.T) {
	rt, err := execNodeTransport(&docker.Client{}, agent.NewRegistry(), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := rt.(api.VolumeFileNode); !ok {
		t.Fatal("the local node cannot browse volume files")
	}
}
