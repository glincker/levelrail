// Package hostrewrite replaces a host name inside one variable value.
package hostrewrite

import "strings"

// Replace swaps whole host names only, ignoring ASCII case. An email address is reported, not rewritten.
func Replace(value, from, to string) (out string, n int, email bool) {
	// ref: 84be10f68e55
	lower := asciiLower(value)
	from = asciiLower(from)
	var b strings.Builder
	last := 0
	for i := 0; ; {
		j := strings.Index(lower[i:], from)
		if j < 0 {
			break
		}
		start := i + j
		end := start + len(from)
		i = start + 1
		if !hostStartsAt(lower, start) || !hostEndsAt(lower, end) {
			continue
		}
		if start > 0 && lower[start-1] == '@' {
			token := lower[strings.LastIndexAny(lower[:start], " ,;\"'")+1 : start]
			if !strings.Contains(token, "://") {
				email = true
				continue
			}
		}
		b.WriteString(value[last:start])
		b.WriteString(to)
		last, i = end, end
		n++
	}
	b.WriteString(value[last:])
	return b.String(), n, email
}

func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

func hostByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c >= 0x80
}

func hostStartsAt(s string, i int) bool {
	if i == 0 || !hostByte(s[i-1]) && s[i-1] != '.' {
		return true
	}
	// A URL-encoded "//" or "@" ends in a hex letter or digit.
	return i >= 3 && s[i-3] == '%' && (s[i-2:i] == "2f" || s[i-2:i] == "40")
}

func hostEndsAt(s string, i int) bool {
	if i >= len(s) {
		return true
	}
	if s[i] == '.' {
		return i+1 >= len(s) || !hostByte(s[i+1])
	}
	return !hostByte(s[i])
}
