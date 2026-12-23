package hwhealth

import (
	"slices"
	"testing"
)

// Captured from a one-bay-used DSM box reporting "System partition failed".
func TestDegradedArraysReportsDSMErrorMember(t *testing.T) {
	mdstat := `Personalities : [raid1]
md2 : active raid1 sata1p5[0]
      19521094528 blocks super 1.2 [1/1] [U]

md1 : active raid1 sata1p2[0]
      2097088 blocks [4/1] [U___]

md0 : active raid1 sata1p1[0](E)
      8388544 blocks [4/1] [E___]

unused devices: <none>
`
	if got := degradedArrays(mdstat, true); !slices.Equal(got, []string{"md0"}) {
		t.Errorf("degradedArrays = %v, want [md0]", got)
	}
}
