package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/spec"
)

// serviceNodeRuntime is an agent runtime that reports health only in container details.
type serviceNodeRuntime struct {
	docker.Runtime
	supported bool
	health    string
	detailErr error
	query     docker.DetailQuery
	log       []docker.LogLine
}

func (r *serviceNodeRuntime) PipelineServicesSupported() bool { return r.supported }

func (r *serviceNodeRuntime) InspectByName(_ context.Context, name string) (*docker.ContainerState, error) {
	return &docker.ContainerState{ID: "c1", Name: name, Running: true}, nil
}

func (r *serviceNodeRuntime) InspectContainerDetails(_ context.Context, q docker.DetailQuery) ([]docker.ContainerDetail, error) {
	r.query = q
	if r.detailErr != nil {
		return nil, r.detailErr
	}
	d := docker.ContainerDetail{ID: "c1"}
	if r.health != "" {
		d.Health = &docker.ContainerHealthDetail{Status: r.health}
	}
	return []docker.ContainerDetail{d}, nil
}

// Logs answers two lines at a time, like an agent's bounded batches.
func (r *serviceNodeRuntime) Logs(_ context.Context, _ string, _ bool, since time.Time) (<-chan docker.LogLine, <-chan error) {
	out, errs := make(chan docker.LogLine, 2), make(chan error)
	for _, l := range r.log {
		if !l.Timestamp.Before(since) && len(out) < 2 {
			out <- l
		}
	}
	close(out)
	close(errs)
	return out, errs
}

func TestNodeServices_HealthComesFromContainerDetails(t *testing.T) {
	for reported, want := range map[string]string{"": "", "none": "", "starting": "starting", "healthy": "healthy"} {
		rt := &serviceNodeRuntime{health: reported}
		st, err := nodeServices{Runtime: rt, instanceID: "me"}.InspectByName(t.Context(), "svc")
		if err != nil || st.Health != want {
			t.Errorf("%q: state = %+v, %v", reported, st, err)
		}
		if rt.query.LabelKey != spec.InstanceLabelKey || rt.query.LabelValue != "me" || rt.query.NamePrefix != "svc" {
			t.Errorf("query = %+v", rt.query)
		}
	}
	rt := &serviceNodeRuntime{detailErr: errors.New("boom")}
	if _, err := (nodeServices{Runtime: rt, instanceID: "me"}).InspectByName(t.Context(), "svc"); err == nil {
		t.Error("unknown health must not read as no health check")
	}
}

func TestNodeServices_TailKeepsTheLastLines(t *testing.T) {
	rt := &serviceNodeRuntime{}
	for i, m := range []string{"a", "b", "c", "d", "e"} {
		rt.log = append(rt.log, docker.LogLine{Message: m, Timestamp: time.Unix(int64(i+1), 0)})
	}
	got, err := nodeServices{Runtime: rt}.TailLogs(t.Context(), "svc", 2)
	if err != nil || got != "d\ne" {
		t.Errorf("tail = %q, %v", got, err)
	}
}

func TestNodeServices_SupportFailsClosed(t *testing.T) {
	for _, tc := range []struct {
		supported bool
		instance  string
		ok        bool
	}{{true, "me", true}, {false, "me", false}, {true, "", false}} {
		err := nodeServices{Runtime: &serviceNodeRuntime{supported: tc.supported}, instanceID: tc.instance}.ServicesSupported()
		if (err == nil) != tc.ok {
			t.Errorf("%+v: %v", tc, err)
		}
	}
}

func TestServiceNodes_DropsOnlyConnectedOldAgents(t *testing.T) {
	nodes := []build.NodeInfo{{Name: "cp", Local: true, Online: true}, {ID: "new", Name: "new", Online: true}, {ID: "old", Name: "old", Online: true}, {ID: "off", Name: "off"}}
	kept, note := serviceNodes(nodes, func(id string) error {
		if id == "new" {
			return nil
		}
		return errOldServiceAgent
	})
	if len(kept) != 3 || kept[1].ID != "new" || kept[2].ID != "off" || !strings.Contains(note, "agent on old") {
		t.Errorf("kept = %+v, note = %q", kept, note)
	}
}
