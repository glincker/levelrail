package spec

import (
	"strings"
	"testing"
)

func TestValidateInit(t *testing.T) {
	ok := Service{Init: []InitContainer{{Name: "migrate", Command: []string{"./migrate"}, Timeout: "2m"}}}
	if err := ok.validateInit("web"); err != nil {
		t.Fatalf("valid init refused: %v", err)
	}
	cases := map[string]Service{
		"needs a command":   {Init: []InitContainer{{Name: "a"}}},
		"used twice":        {Init: []InitContainer{{Name: "a", Command: []string{"x"}}, {Name: "a", Command: []string{"x"}}}},
		"positive duration": {Init: []InitContainer{{Name: "a", Command: []string{"x"}, Timeout: "soon"}}},
		"lowercase name":    {Init: []InitContainer{{Name: "A_b", Command: []string{"x"}}}},
	}
	for want, svc := range cases {
		if err := svc.validateInit("web"); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: got %v", want, err)
		}
	}
}
