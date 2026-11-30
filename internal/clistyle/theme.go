package clistyle

import (
	"sort"
	"strconv"
	"strings"
)

// DefaultThemeName is the palette used when nothing else is chosen.
const DefaultThemeName = "default"

// EnvTheme is the environment variable that picks a theme.
const EnvTheme = "LEVELRAIL_THEME"

// RoleStyle is one role in a theme. A zero C256 or ANSI16 means "no foreground
// color at that depth", so a role can be only bold or only dim.
type RoleStyle struct {
	RGB    string // optional "rrggbb" for truecolor, else the 256 index is used
	C256   int
	ANSI16 int // full SGR parameter, for example 32 or 90
	Bold   bool
	Dim    bool
}

// Theme is a named palette over the semantic roles.
type Theme struct {
	Name        string
	Description string
	Roles       map[Role]RoleStyle
	// BrandLight replaces the brand role on a light background.
	BrandLight RoleStyle
}

// Role returns the style for r, with the light background brand shade when light.
func (t Theme) Role(r Role, light bool) RoleStyle {
	if r == RoleBrand && light {
		return t.BrandLight
	}
	return t.Roles[r]
}

var roleNames = []struct {
	role Role
	name string
}{
	{RoleOK, "ok"}, {RoleWarn, "warn"}, {RoleFail, "fail"}, {RoleHint, "hint"},
	{RoleMuted, "muted"}, {RoleBrand, "brand"}, {RoleAccent, "accent"},
}

// Roles lists every role in display order.
func Roles() []Role {
	out := make([]Role, len(roleNames))
	for i, rn := range roleNames {
		out[i] = rn.role
	}
	return out
}

// RoleName is the stable lowercase name of r.
func RoleName(r Role) string {
	for _, rn := range roleNames {
		if rn.role == r {
			return rn.name
		}
	}
	return "unknown"
}

// tokenTheme builds a theme from the generated web token palette for one web theme id.
func tokenTheme(id, desc string) Theme {
	roles := tokenRoleStyles[id]
	light := tokenRoleStyles["light"][RoleBrand]
	return Theme{Name: id, Description: desc, Roles: roles, BrandLight: light}
}

// builtinThemes is the registry. The ids light, dark, oled and system match the
// dashboard theme ids; "default" is the original CLI palette and stays byte-identical.
var builtinThemes = buildThemes()

func buildThemes() []Theme {
	def := Theme{
		Name:        DefaultThemeName,
		Description: "Balanced colors for dark and unknown backgrounds",
		Roles: map[Role]RoleStyle{
			RoleOK:     {RGB: "16a34a", C256: 34, ANSI16: 32},
			RoleWarn:   {RGB: "fbbf24", C256: 214, ANSI16: 33},
			RoleFail:   {RGB: "dc2626", C256: 160, ANSI16: 31},
			RoleHint:   {RGB: "8b949e", C256: 244, ANSI16: 90},
			RoleMuted:  {Dim: true},
			RoleBrand:  {RGB: "2fb3dc", C256: 38, ANSI16: 36},
			RoleAccent: {RGB: "fbbf24", C256: 214, ANSI16: 33},
		},
		BrandLight: RoleStyle{RGB: "107292", C256: 31, ANSI16: 36},
	}
	// A terminal cannot report its background, so system uses the default palette.
	system := def
	system.Name = "system"
	system.Description = "Follows the dashboard system choice, uses the default palette"
	hc := Theme{
		Name:        "high-contrast",
		Description: "Bold, strongest colors for accessibility (CLI only)",
		Roles: map[Role]RoleStyle{
			RoleOK:     {RGB: "4ade80", C256: 82, ANSI16: 92, Bold: true},
			RoleWarn:   {RGB: "fde047", C256: 226, ANSI16: 93, Bold: true},
			RoleFail:   {RGB: "ff5555", C256: 196, ANSI16: 91, Bold: true},
			RoleHint:   {RGB: "d0d7de", C256: 252, ANSI16: 37, Bold: true},
			RoleMuted:  {RGB: "d0d7de", C256: 252, ANSI16: 37},
			RoleBrand:  {RGB: "67e8f9", C256: 51, ANSI16: 96, Bold: true},
			RoleAccent: {RGB: "fdba74", C256: 215, ANSI16: 93, Bold: true},
		},
		BrandLight: RoleStyle{RGB: "0e7490", C256: 30, ANSI16: 36, Bold: true},
	}
	return []Theme{
		def,
		tokenTheme("light", "Dashboard light palette, readable on light terminals"),
		tokenTheme("dark", "Dashboard dark palette"),
		tokenTheme("oled", "Dashboard OLED palette for true black screens"),
		system,
		hc,
	}
}

// Themes returns the built-in themes in registry order.
func Themes() []Theme {
	out := make([]Theme, len(builtinThemes))
	copy(out, builtinThemes)
	return out
}

// ThemeNames returns the sorted theme names.
func ThemeNames() []string {
	names := make([]string, 0, len(builtinThemes))
	for _, t := range builtinThemes {
		names = append(names, t.Name)
	}
	sort.Strings(names)
	return names
}

// LookupTheme finds a theme by case-insensitive name.
func LookupTheme(name string) (Theme, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, t := range builtinThemes {
		if t.Name == name {
			return t, true
		}
	}
	return Theme{}, false
}

// ThemeChoice is a resolved theme and where it came from.
type ThemeChoice struct {
	Theme  Theme
	Source string // flag, env, account, saved or default
	// Unknown is the rejected name when a source named a theme that does not exist.
	Unknown string
}

// ResolveTheme picks the first non-empty of flag, LEVELRAIL_THEME, the cached
// account theme and the locally saved theme. An unknown name falls back to default and is reported in Unknown. Theme
// choice never changes the color mode, see Styler.
func ResolveTheme(flag string, lookup Lookup, account, saved string) ThemeChoice {
	envVal := ""
	if lookup != nil {
		envVal, _ = lookup(EnvTheme)
	}
	for _, c := range []struct{ src, val string }{{"flag", flag}, {"env", envVal}, {"account", account}, {"saved", saved}} {
		val := strings.TrimSpace(c.val)
		if val == "" {
			continue
		}
		if t, ok := LookupTheme(val); ok {
			return ThemeChoice{Theme: t, Source: c.src}
		}
		return ThemeChoice{Theme: builtinThemes[0], Source: "default", Unknown: val}
	}
	return ThemeChoice{Theme: builtinThemes[0], Source: "default"}
}

// prefix is the escape sequence that opens style rs at depth m, empty for ModeNone.
func (rs RoleStyle) prefix(m Mode) string {
	if m == ModeNone {
		return ""
	}
	var b strings.Builder
	if rs.Bold {
		b.WriteString("\x1b[1m")
	}
	if rs.Dim {
		b.WriteString(dim)
	}
	switch {
	case m == ModeTrueColor && len(rs.RGB) == 6:
		if v, err := strconv.ParseUint(rs.RGB, 16, 32); err == nil {
			b.WriteString("\x1b[38;2;" + strconv.Itoa(int(v>>16&0xff)) + ";" + strconv.Itoa(int(v>>8&0xff)) + ";" + strconv.Itoa(int(v&0xff)) + "m")
			return b.String()
		}
		fallthrough
	case m >= Mode256 && rs.C256 != 0:
		b.WriteString("\x1b[38;5;" + strconv.Itoa(rs.C256) + "m")
	case m == Mode16 && rs.ANSI16 != 0:
		b.WriteString("\x1b[" + strconv.Itoa(rs.ANSI16) + "m")
	}
	return b.String()
}
