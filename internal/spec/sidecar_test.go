package spec

import (
	"strings"
	"testing"
)

func TestValidateSidecars(t *testing.T) {
	ok := Service{Sidecars: []Sidecar{{Name: "logs", Image: "vector:0.40"}}}
	if err := ok.validateSidecars("web"); err != nil {
		t.Fatalf("valid sidecar refused: %v", err)
	}
	cases := map[string]Service{
		"needs an image": {Sidecars: []Sidecar{{Name: "a"}}},
		"used twice":     {Sidecars: []Sidecar{{Name: "a", Image: "x"}, {Name: "a", Image: "x"}}},
		"lowercase name": {Sidecars: []Sidecar{{Name: "A_b", Image: "x"}}},
	}
	for want, svc := range cases {
		if err := svc.validateSidecars("web"); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: got %v", want, err)
		}
	}
}
