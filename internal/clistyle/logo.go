package clistyle

import (
	"io"
	"strings"
)

// LogoSize picks one of the three renderings.
type LogoSize int

// The three logo renderings.
const (
	LogoCompact LogoSize = iota
	LogoMedium
	LogoWordmark
)

// The mark is one solid stack of three rails with chamfered corners, each tier two columns in from the one below, three rows tall like the
// favicon's three bars; the color ramp tells the tiers apart. No gaps, so it reads as one shape.
var markLines = []string{
	"    ▟██▙",
	"  ▟██████▙",
	"▟██████████▙",
}

var (
	compactLines = markLines
	mediumLines  = markLines
)

const (
	wordmarkMark = "▟█▙"
	wordmarkRest = " levelrail   self-hosted deploys   lrail help"
	// Plain console fallback when block characters are not safe.
	wordmarkASCII = "levelrail   self-hosted deploys   lrail help"
)

// Ramp rows top to bottom: light, middle, dark. Values from the favicon.
var (
	rampDark  = [3]color{{rgb{0x58, 0xb1, 0xce}, 74, 96}, {rgb{0x2f, 0xb3, 0xdc}, 38, 36}, {rgb{0x10, 0x72, 0x92}, 31, 36}}
	rampLight = [3]color{{rgb{0x58, 0xb1, 0xce}, 74, 96}, {rgb{0x10, 0x72, 0x92}, 31, 36}, {rgb{0x08, 0x4f, 0x67}, 24, 36}}
)

// LogoString renders the logo. Without unicode every size is the ASCII wordmark.
func LogoString(size LogoSize, mode Mode, light, unicode bool) string {
	if !unicode {
		return wordmarkASCII + "\n"
	}
	ramp := rampDark
	if light {
		ramp = rampLight
	}
	paint := func(row int, t string) string {
		if mode == ModeNone || t == "" {
			return t
		}
		return fg(mode, ramp[row]) + t + reset
	}
	var b strings.Builder
	switch size {
	case LogoMedium:
		for i, l := range mediumLines {
			b.WriteString(paint(i, l))
			b.WriteByte('\n')
		}
	case LogoWordmark:
		b.WriteString(paint(1, wordmarkMark))
		b.WriteString(wordmarkRest)
		b.WriteByte('\n')
	default:
		for i, l := range compactLines {
			b.WriteString(paint(i, l))
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// bold is local to the banner so the product name stands out beside the mark.
const bold = "\x1b[1m"

// bannerGap separates the mark from the text beside it.
const bannerGap = "   "

// BannerString draws the medium mark with up to six text lines beside it, vertically centered
// on the mark: line 0 is the product name in the brand color, the rest are muted. The mark
// is skipped without unicode, so the text stands alone. Escape-free when mode is ModeNone.
func BannerString(mode Mode, light, unicode bool, info []string) string {
	if !unicode {
		return strings.Join(info, "\n") + "\n"
	}
	ramp := rampDark
	if light {
		ramp = rampLight
	}
	width := 0
	for _, l := range mediumLines {
		if n := len([]rune(l)); n > width {
			width = n
		}
	}
	top := (len(mediumLines) - len(info)) / 2
	if top < 0 {
		top = 0
	}
	var b strings.Builder
	for i, l := range mediumLines {
		if mode == ModeNone {
			b.WriteString(l)
		} else {
			b.WriteString(fg(mode, ramp[i]) + l + reset)
		}
		if j := i - top; j >= 0 && j < len(info) {
			b.WriteString(strings.Repeat(" ", width-len([]rune(l))) + bannerGap)
			switch {
			case mode == ModeNone:
				b.WriteString(info[j])
			case j == 0:
				b.WriteString(bold + fg(mode, ramp[1]) + info[j] + reset)
			default:
				b.WriteString(dim + info[j] + reset)
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// RenderLogo writes the logo to w.
func RenderLogo(w io.Writer, size LogoSize, mode Mode, light, unicode bool) error {
	_, err := io.WriteString(w, LogoString(size, mode, light, unicode))
	return err
}
