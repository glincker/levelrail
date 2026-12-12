package experimental

import (
	"strings"
	"testing"
)

func TestDefaultOffAndOnWhenListed(t *testing.T) {
	for _, f := range All() {
		t.Run(string(f), func(t *testing.T) {
			t.Setenv(EnvVar, "")
			Reset()
			if Enabled(f) != DefaultOn(f) {
				t.Fatalf("%s enabled by default: %v, want %v", f, Enabled(f), DefaultOn(f))
			}
			t.Setenv(EnvVar, " "+strings.ToUpper(string(f))+" , ")
			Reset()
			if !Enabled(f) {
				t.Fatalf("%s not enabled when listed", f)
			}
			for _, other := range All() {
				if other != f && Enabled(other) && !DefaultOn(other) {
					t.Fatalf("%s leaked on with only %s listed", other, f)
				}
			}
		})
	}
	Reset()
}

func TestParse(t *testing.T) {
	tests := []struct {
		in      string
		want    int
		wantErr bool
	}{
		{"", 0, false},
		{"iac,ai-chat", 2, false},
		{"cloud", 1, false},
		{"iac,nope", 0, true},
	}
	for _, tc := range tests {
		got, err := Parse(tc.in)
		if (err != nil) != tc.wantErr || len(got) != tc.want {
			t.Errorf("Parse(%q) = %v, %v", tc.in, got, err)
		}
	}
}

func TestCloudDefaultOff(t *testing.T) {
	t.Setenv(EnvVar, "")
	Reset()
	defer Reset()
	if Enabled(Cloud) {
		t.Fatal("cloud must default off")
	}
	t.Setenv(EnvVar, "cloud")
	Reset()
	if !Enabled(Cloud) {
		t.Fatal("cloud should enable from APP_EXPERIMENTAL")
	}
}

func TestLenientLoadIgnoresTypos(t *testing.T) {
	t.Setenv(EnvVar, "iac,typo")
	Reset()
	defer Reset()
	if !Enabled(IaC) || Enabled(AIChat) {
		t.Fatal("lenient load wrong")
	}
	if Validate() == nil {
		t.Fatal("Validate should flag the typo")
	}
}

func TestGraduatedDefaultsAndChoiceWins(t *testing.T) {
	t.Setenv(EnvVar, "")
	Reset()
	defer Reset()
	for _, f := range []Feature{GitPush, IaC} {
		if !Enabled(f) {
			t.Fatalf("%s should be on when never chosen", f)
		}
		SetRuntime(f, false)
		if Enabled(f) {
			t.Fatalf("%s: an explicit off must beat the default", f)
		}
	}
	Reset()
	ApplyAtBoot(GitPush, false)
	if Enabled(GitPush) {
		t.Fatal("a stored off must survive boot")
	}
	Reset()
	if Enabled(ResourceAdvisor) {
		t.Fatal("the advisor stays off by default")
	}
}
