package baseimage

import (
	"reflect"
	"testing"

	"github.com/glincker/levelrail/internal/buildevent"
)

func TestCollectorRecordsMovableBases(t *testing.T) {
	c := NewCollector()
	forwarded := 0
	p := c.Wrap(func(buildevent.ProgressEvent) { forwarded++ })
	for _, s := range []string{
		"[internal] load metadata for docker.io/library/alpine:3.19",
		"[internal] load metadata for docker.io/library/golang:1.24@sha256:bbb",
		"[build 1/3] FROM docker.io/library/golang:1.24@sha256:bbb",
		"[stage-1 1/2] FROM docker.io/library/alpine:3.19@sha256:aaa",
		"[linux/arm64 1/2] FROM ghcr.io/acme/base@sha256:ccc",
		"[2/2] RUN echo FROM evil.example/x:1@sha256:ddd",
	} {
		p(buildevent.ProgressEvent{Step: s})
	}
	want := []Base{
		{Ref: "docker.io/library/alpine:3.19", Digest: "sha256:aaa"},
		{Ref: "ghcr.io/acme/base:latest", Digest: "sha256:ccc"},
	}
	if got := c.Bases(); !reflect.DeepEqual(got, want) {
		t.Fatalf("bases = %+v, want %+v", got, want)
	}
	if forwarded != 6 {
		t.Fatalf("forwarded = %d, want 6", forwarded)
	}
}
