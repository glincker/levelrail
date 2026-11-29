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

var compactLines = []string{
	"    ▟████▙",
	"  ▟████████▙",
	"▟████████████▙",
}

var mediumLines = []string{
	"        ▄██████████▄",
	"        ▀██████████▀",
	"",
	"    ▄██████████████████▄",
	"    ▀██████████████████▀",
	"",
	"▄██████████████████████████▄",
	"▀██████████████████████████▀",
}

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
			b.WriteString(paint(i/3, l))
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

// RenderLogo writes the logo to w.
func RenderLogo(w io.Writer, size LogoSize, mode Mode, light, unicode bool) error {
	_, err := io.WriteString(w, LogoString(size, mode, light, unicode))
	return err
}
