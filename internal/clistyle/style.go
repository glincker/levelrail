package clistyle

import "strconv"

// Role is a semantic style. Callers always pair it with a word or symbol.
type Role int

// Semantic roles.
const (
	RoleOK Role = iota
	RoleWarn
	RoleFail
	RoleHint
	RoleMuted
	RoleBrand
	RoleAccent
)

type rgb struct{ r, g, b uint8 }

// color holds one role in every depth; sgr16 is the full SGR parameter.
type color struct {
	tc    rgb
	c256  int
	sgr16 int
}

const (
	reset = "\x1b[0m"
	dim   = "\x1b[2m"
)

var (
	colOK     = color{rgb{0x16, 0xa3, 0x4a}, 34, 32}
	colWarn   = color{rgb{0xfb, 0xbf, 0x24}, 214, 33}
	colFail   = color{rgb{0xdc, 0x26, 0x26}, 160, 31}
	colHint   = color{rgb{0x8b, 0x94, 0x9e}, 244, 90}
	colAccent = color{rgb{0xfb, 0xbf, 0x24}, 214, 33}
	// Brand differs by background, see roleColor.
	brandDark  = color{rgb{0x2f, 0xb3, 0xdc}, 38, 36}
	brandLight = color{rgb{0x10, 0x72, 0x92}, 31, 36}
)

// Styler paints text for one stream. The zero value paints nothing.
type Styler struct {
	mode  Mode
	light bool
}

// New returns a Styler. light picks the light background brand shade, the
// default (dark) is used when the background is unknown.
func New(mode Mode, light bool) Styler { return Styler{mode: mode, light: light} }

// Mode is the depth this Styler paints at.
func (s Styler) Mode() Mode { return s.mode }

// OK paints t with the ok role.
func (s Styler) OK(t string) string { return s.paint(RoleOK, t) }

// Warn paints t with the warn role.
func (s Styler) Warn(t string) string { return s.paint(RoleWarn, t) }

// Fail paints t with the fail role.
func (s Styler) Fail(t string) string { return s.paint(RoleFail, t) }

// Hint paints t with the hint role.
func (s Styler) Hint(t string) string { return s.paint(RoleHint, t) }

// Muted paints t with the muted role.
func (s Styler) Muted(t string) string { return s.paint(RoleMuted, t) }

// Brand paints t with the brand role.
func (s Styler) Brand(t string) string { return s.paint(RoleBrand, t) }

// Accent paints t with the accent role.
func (s Styler) Accent(t string) string { return s.paint(RoleAccent, t) }

func (s Styler) paint(r Role, t string) string {
	if s.mode == ModeNone || t == "" {
		return t
	}
	if r == RoleMuted {
		return dim + t + reset
	}
	return fg(s.mode, s.roleColor(r)) + t + reset
}

func (s Styler) roleColor(r Role) color {
	switch r {
	case RoleOK:
		return colOK
	case RoleWarn:
		return colWarn
	case RoleFail:
		return colFail
	case RoleHint:
		return colHint
	case RoleAccent:
		return colAccent
	}
	if s.light {
		return brandLight
	}
	return brandDark
}

// fg returns the foreground escape for c at depth m. Callers skip ModeNone.
func fg(m Mode, c color) string {
	switch m {
	case ModeTrueColor:
		return "\x1b[38;2;" + strconv.Itoa(int(c.tc.r)) + ";" + strconv.Itoa(int(c.tc.g)) + ";" + strconv.Itoa(int(c.tc.b)) + "m"
	case Mode256:
		return "\x1b[38;5;" + strconv.Itoa(c.c256) + "m"
	}
	return "\x1b[" + strconv.Itoa(c.sgr16) + "m"
}
