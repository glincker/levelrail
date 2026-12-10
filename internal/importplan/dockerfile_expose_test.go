package importplan

import (
	"slices"
	"testing"
)

func TestScanDockerfileExpose(t *testing.T) {
	tests := []struct {
		name       string
		text       string
		want       []int
		unresolved bool
	}{
		{"env", "FROM a\nENV HTTP_PORT=8080 HTTPS_PORT=8443\nEXPOSE $HTTP_PORT $HTTPS_PORT\n", []int{8080, 8443}, false},
		{"arg braces", "ARG P=9000\nFROM a\nARG P\nEXPOSE ${P}/tcp", []int{9000}, false},
		{"colon default", "FROM a\nEXPOSE ${P:-81} ${Q-82}", []int{81, 82}, false},
		{"continuation and chain", "FROM a\nARG BASE=5000\nENV A=1 \\\n  # note\n  PORT=${BASE}\nEXPOSE $PORT", []int{5000}, false},
		{"stage inherit", "FROM a AS base\nENV PORT 4000\nFROM base\nEXPOSE $PORT", []int{4000}, false},
		{"other stage", "FROM a\nENV PORT=1\nFROM b\nEXPOSE $PORT", nil, true},
		{"undefined", "FROM a\nARG PORT\nEXPOSE $PORT", nil, true},
		{"no expose", "FROM a\n", nil, false},
	}
	for _, tt := range tests {
		ports, _, unresolved := scanDockerfile(tt.text)
		if !slices.Equal(ports, tt.want) || unresolved != tt.unresolved {
			t.Errorf("%s: got %v %v, want %v %v", tt.name, ports, unresolved, tt.want, tt.unresolved)
		}
	}
}
