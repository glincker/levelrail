package compose

import "testing"

func TestParseDotenvCommentOnlyValue(t *testing.T) {
	got, err := parseDotenv("A= # note\nB=#literal\nC=x # note\n")
	if err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{"A": "", "B": "#literal", "C": "x"} {
		if got[k] != want {
			t.Errorf("%s = %q, want %q", k, got[k], want)
		}
	}
}
