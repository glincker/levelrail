package importplan

import (
	"slices"
	"testing"
)

func TestParseDockerfile_FinalStagePorts(t *testing.T) {
	tests := []struct {
		name, text string
		want       []int
		unresolved bool
	}{
		{name: "build stage dropped", text: "FROM node AS build\nEXPOSE 3000\nFROM nginx\nEXPOSE 80\n", want: []int{80}},
		{name: "inherited from base", text: "FROM node AS base\nEXPOSE 3000\nFROM base\n", want: []int{3000}},
		{name: "only build stage exposes", text: "FROM node AS build\nEXPOSE 3000\nFROM nginx\n"},
		{name: "unresolved in final stage", text: "FROM node\nEXPOSE 3000\nFROM nginx\nEXPOSE $NOPE\n", unresolved: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ports, _ := ParseDockerfile(tt.text)
			if !slices.Equal(ports, tt.want) {
				t.Errorf("ports = %v, want %v", ports, tt.want)
			}
			if got := ExposeUnresolved(tt.text); got != tt.unresolved {
				t.Errorf("unresolved = %v, want %v", got, tt.unresolved)
			}
		})
	}
}
