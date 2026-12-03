package serverready

import (
	"context"
	"runtime"
	"strconv"
	"strings"
	"unicode"
)

const (
	darwinLsof    = "/usr/sbin/lsof"
	holderNameMax = 64
)

// LocalTCPHolderName names the program listening on a TCP port, using only what an
// unprivileged account can see; "" means it could not be determined.
func LocalTCPHolderName(ctx context.Context, port int) string {
	// ref: 30e126f9d2c7
	if runtime.GOOS == "darwin" {
		// lsof exits non zero when nothing is visible, which leaves no output to read.
		out, err := run(ctx, darwinLsof, "+c", "0", "-nP", "-iTCP:"+strconv.Itoa(port), "-sTCP:LISTEN", "-F", "pc")
		if err != nil {
			return ""
		}
		return ParseLsofNames(out)
	}
	l, ok := HostTCPHolder(ctx, port)
	if !ok {
		return ""
	}
	return cleanName(l.Process)
}

// ParseLsofNames reads `lsof -F pc` into the distinct program names.
func ParseLsofNames(out string) string {
	var names []string
	seen := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		if !strings.HasPrefix(line, "c") {
			continue
		}
		if n := cleanName(line[1:]); n != "" && !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	return strings.Join(names, ", ")
}

// cleanName keeps a program name safe to print: another process chose it.
func cleanName(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, strings.TrimSpace(s))
	if r := []rune(s); len(r) > holderNameMax {
		s = string(r[:holderNameMax])
	}
	return s
}
