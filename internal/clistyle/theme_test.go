package clistyle

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestTheme_RegistryAndRoles(t *testing.T) {
	want := []string{"dark", "default", "high-contrast", "light", "oled", "system"}
	got := ThemeNames()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("names = %v, want %v", got, want)
	}
	for _, th := range Themes() {
		if th.Description == "" {
			t.Errorf("%s has no description", th.Name)
		}
		for _, r := range Roles() {
			rs := th.Role(r, false)
			if rs == (RoleStyle{}) {
				t.Errorf("%s role %s is empty", th.Name, RoleName(r))
			}
			// Pure white (231, 15) or black (16, 0) text would vanish on one background.
			if rs.C256 == 231 || rs.C256 == 15 || rs.C256 == 16 || rs.RGB == "ffffff" || rs.RGB == "000000" {
				t.Errorf("%s role %s uses pure white or black", th.Name, RoleName(r))
			}
		}
	}
	hc, _ := LookupTheme("HIGH-contrast")
	if !hc.Role(RoleFail, false).Bold {
		t.Error("high-contrast fail should be bold")
	}
	if _, ok := LookupTheme("nope"); ok {
		t.Error("unknown theme found")
	}
}

func TestTheme_ResolutionOrder(t *testing.T) {
	tests := []struct {
		name    string
		flag    string
		env     Lookup
		account string
		saved   string
		want    string
		source  string
		unknown string
	}{
		{"flag wins", "light", env(EnvTheme, "high-contrast"), "dark", "default", "light", "flag", ""},
		{"env beats account", "", env(EnvTheme, "high-contrast"), "dark", "light", "high-contrast", "env", ""},
		{"account beats saved", "", env(), "dark", "light", "dark", "account", ""},
		{"saved", "", env(), "", "light", "light", "saved", ""},
		{"default", "", env(), "", "", "default", "default", ""},
		{"unknown flag falls back", "neon", env(EnvTheme, "light"), "", "", "default", "default", "neon"},
		{"unknown env falls back", "", env(EnvTheme, "neon"), "", "light", "default", "default", "neon"},
		{"case and space", " Light ", env(), "", "", "light", "flag", ""},
		{"nil lookup", "", nil, "", "", "default", "default", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := ResolveTheme(tc.flag, tc.env, tc.account, tc.saved)
			if c.Theme.Name != tc.want || c.Source != tc.source || c.Unknown != tc.unknown {
				t.Fatalf("got %s/%s/%q, want %s/%s/%q", c.Theme.Name, c.Source, c.Unknown, tc.want, tc.source, tc.unknown)
			}
		})
	}
}

func TestTheme_NeverOverridesColorOff(t *testing.T) {
	cases := []struct {
		name string
		env  Lookup
		tty  bool
		opts Options
	}{
		{"NO_COLOR", env("NO_COLOR", "1"), true, Options{}},
		{"non tty", env(), false, Options{}},
		{"json", env(), true, Options{JSON: true}},
		{"ci", env(), true, Options{CI: true}},
		{"no-color flag", env(), true, Options{NoColor: true}},
		{"dumb", env("TERM", "dumb"), true, Options{}},
		{"CLICOLOR 0", env("CLICOLOR", "0"), true, Options{}},
	}
	for _, th := range Themes() {
		for _, tc := range cases {
			t.Run(th.Name+"/"+tc.name, func(t *testing.T) {
				mode := DetectModeTTY(tc.env, tc.tty, tc.opts)
				if mode != ModeNone {
					t.Fatalf("mode = %v", mode)
				}
				st := New(mode, false).WithTheme(th)
				for _, s := range []string{st.OK("x"), st.Warn("x"), st.Fail("x"), st.Hint("x"), st.Muted("x"), st.Brand("x"), st.Accent("x")} {
					if s != "x" {
						t.Fatalf("escape leaked: %q", s)
					}
				}
			})
		}
	}
}

func TestTheme_DefaultGoldenUnchanged(t *testing.T) {
	// Escapes copied from the pre-theme palette, so the default stays byte-identical.
	want := map[Mode][7]string{
		ModeTrueColor: {"\x1b[38;2;22;163;74m", "\x1b[38;2;251;191;36m", "\x1b[38;2;220;38;38m", "\x1b[38;2;139;148;158m", "\x1b[2m", "\x1b[38;2;47;179;220m", "\x1b[38;2;251;191;36m"},
		Mode256:       {"\x1b[38;5;34m", "\x1b[38;5;214m", "\x1b[38;5;160m", "\x1b[38;5;244m", "\x1b[2m", "\x1b[38;5;38m", "\x1b[38;5;214m"},
		Mode16:        {"\x1b[32m", "\x1b[33m", "\x1b[31m", "\x1b[90m", "\x1b[2m", "\x1b[36m", "\x1b[33m"},
	}
	def, _ := LookupTheme(DefaultThemeName)
	for mode, pre := range want {
		for _, st := range []Styler{New(mode, false), New(mode, false).WithTheme(def)} {
			got := [7]string{st.OK("t"), st.Warn("t"), st.Fail("t"), st.Hint("t"), st.Muted("t"), st.Brand("t"), st.Accent("t")}
			for i := range got {
				if got[i] != pre[i]+"t"+reset {
					t.Errorf("%s role %d = %q", mode, i, got[i])
				}
			}
		}
	}
	if got := New(ModeTrueColor, true).Brand("t"); got != "\x1b[38;2;16;114;146mt"+reset {
		t.Errorf("light brand = %q", got)
	}
	for _, name := range []string{"compact", "medium", "wordmark"} {
		for _, m := range []Mode{ModeNone, Mode16, Mode256, ModeTrueColor} {
			path := filepath.Join("testdata", "logo_"+name+"_"+m.String()+".golden")
			raw, err := os.ReadFile(path) //nolint:gosec // fixed testdata path
			if err != nil {
				t.Fatal(err)
			}
			if got := LogoString(sizes[name], m, false, true); got != string(raw) {
				t.Errorf("golden mismatch %s", path)
			}
		}
	}
}

func TestTheme_MatchesWebThemeIDs(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "components", "ThemeProvider.tsx")) //nolint:gosec // fixed repo path
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`export type Theme = ([^\n]+)`).FindSubmatch(raw)
	if m == nil {
		t.Fatal("Theme type not found in ThemeProvider.tsx")
	}
	ids := regexp.MustCompile(`'([a-z-]+)'`).FindAllSubmatch(m[1], -1)
	if len(ids) == 0 {
		t.Fatal("no theme ids parsed")
	}
	for _, id := range ids {
		if _, ok := LookupTheme(string(id[1])); !ok {
			t.Errorf("web theme id %q has no CLI theme", id[1])
		}
	}
}
