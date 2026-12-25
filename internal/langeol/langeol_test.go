package langeol

import (
	"slices"
	"testing"
	"time"
)

func TestJudge(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct{ product, cycle, want string }{
		{Node, "16", StatusExpired},
		{Node, "24", StatusSupported},
		{Node, "99", StatusUnknown},
		{Python, "3.8", StatusExpired},
		{Python, "3.11", StatusSupported},
		{Ruby, "3.4", StatusSupported},
		{PHP, "8.2", StatusEnding},
		{Go, "1.25", StatusExpired},
		{Go, "1.27", StatusSupported},
		{Java, "17", StatusSupported},
		{DotNet, "8", StatusExpired},
		{Debian, "11", StatusExpired},
		{Alpine, "3.21", StatusExpired},
		{"cobol", "1", StatusUnknown},
	} {
		if got, _ := Shipped().Judge(tc.product, tc.cycle, now, 90); got != tc.want {
			t.Errorf("%s %s: %s, want %s", tc.product, tc.cycle, got, tc.want)
		}
	}
	// Past an "at least until" date nothing is known.
	// An "at least" date is warned about as it nears.
	if got, _ := Shipped().Judge(Java, "17", time.Date(2028, 12, 15, 0, 0, 0, 0, time.UTC), 90); got != StatusEnding {
		t.Fatalf("near an at least date: %s", got)
	}
	if got, _ := Shipped().Judge(Java, "17", now.AddDate(5, 0, 0), 90); got != StatusUnknown {
		t.Errorf("java 17 past its at least date: %s", got)
	}
	if got := Shipped().Targets(Node, "16", now, 90); len(got) == 0 || got[0] != "22" || got[len(got)-1] != "26" {
		t.Errorf("node targets: %v", got)
	}
	if Shipped().Stale(now, 180) || !Shipped().Stale(now.AddDate(1, 0, 0), 180) {
		t.Error("stale table not told apart")
	}
}

func TestDetect(t *testing.T) {
	t.Parallel()
	pairs := func(in []Finding) []string {
		var out []string
		for _, f := range in {
			out = append(out, f.Product+" "+f.Cycle)
		}
		slices.Sort(out)
		return out
	}
	for _, tc := range []struct {
		got, want []string
	}{
		{pairs(FromEnv([]string{"PATH=/bin", "NODE_VERSION=16.20.2", "JAVA_VERSION=1.8.0_392"})), []string{"java 8", "node 16"}},
		{pairs(FromImageRef("python:3.8-slim-buster", SourceImageRef)), []string{"debian 10", "python 3.8"}},
		{pairs(FromImageRef("docker.io/library/node:16-alpine3.18@sha256:ab", SourceImageRef)), []string{"alpine 3.18", "node 16"}},
		{pairs(FromImageRef("mcr.microsoft.com/dotnet/aspnet:6.0", SourceImageRef)), []string{"dotnet 6"}},
		{pairs(FromImageRef("bitnami/node:16", SourceImageRef)), nil},
		{pairs(FromImageRef("node:lts", SourceImageRef)), nil},
		{pairs(FromFile("package.json", `{"engines":{"node":">=16"}}`)), nil},
		{pairs(FromFile(".nvmrc", "v16.3\n")), []string{"node 16"}},
		{pairs(Merge(FromFile("go.mod", "go 1.20\n"), nil)), []string{"go 1.20"}},
		{pairs(Merge(append(FromFile("go.mod", "go 1.20\n"), FromFile("Dockerfile", "FROM golang:1.27\n")...))), []string{"go 1.27"}},
	} {
		if !slices.Equal(tc.got, tc.want) {
			t.Errorf("got %v, want %v", tc.got, tc.want)
		}
	}
}
