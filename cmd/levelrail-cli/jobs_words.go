package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/kit/cronexpr"
)

// cronWords says a 5 field cron line or @shortcut in words, naming zone. It
// returns "" for a line it cannot put plainly, so nothing is guessed.
func cronWords(expr, zone string) string {
	// ref: 1900388b9bf8
	switch strings.ToLower(strings.TrimSpace(expr)) {
	case "@hourly":
		expr = "0 * * * *"
	case "@daily", "@midnight":
		expr = "0 0 * * *"
	case "@weekly":
		expr = "0 0 * * 0"
	case "@monthly":
		expr = "0 0 1 * *"
	case "@yearly", "@annually":
		expr = "0 0 1 1 *"
	}
	if _, err := cronexpr.Parse(expr); err != nil {
		return ""
	}
	f := strings.Fields(expr)
	when := cronTimeWords(f[0], f[1])
	days, okDays := cronDayWords(f[2], f[4])
	months, okMonths := cronList(f[3], func(n int) string { return time.Month(n).String() })
	if when == "" || !okDays || !okMonths {
		return ""
	}
	if days == "" && strings.HasPrefix(when, "at ") {
		days = "every day"
	}
	out := strings.TrimSpace(days + " " + when)
	if days != "" && strings.HasPrefix(when, "every ") {
		out = when + " " + days
	}
	if f[3] != "*" {
		out += " in " + months
	}
	return out + " (" + zone + ")"
}

func cronTimeWords(minute, hour string) string {
	m, mErr := strconv.Atoi(minute)
	every, step := strings.CutPrefix(minute, "*/")
	switch {
	case mErr == nil:
		if hour == "*" {
			return fmt.Sprintf("every hour at minute %d", m)
		}
		if n, ok := strings.CutPrefix(hour, "*/"); ok {
			return fmt.Sprintf("every %s hours at minute %d", n, m)
		}
		if from, to, ok := cronRange(hour); ok {
			return fmt.Sprintf("every hour at minute %d from %02d:00 through %02d:00", m, from, to)
		}
		var times []string
		for _, h := range strings.Split(hour, ",") {
			n, err := strconv.Atoi(h)
			if err != nil {
				return ""
			}
			times = append(times, fmt.Sprintf("%02d:%02d", n, m))
		}
		return "at " + joinWords(times)
	case minute == "*" || step:
		base := "every minute"
		if step && every != "1" {
			base = "every " + every + " minutes"
		}
		if hour == "*" {
			return base
		}
		if from, to, ok := cronRange(hour); ok {
			return fmt.Sprintf("%s from %02d:00 to %02d:59", base, from, to)
		}
		if n, err := strconv.Atoi(hour); err == nil {
			return fmt.Sprintf("%s from %02d:00 to %02d:59", base, n, n)
		}
	}
	return ""
}

// cronDayWords is "" for every day. Cron runs on either day field when both are set.
func cronDayWords(dom, dow string) (string, bool) {
	var parts []string
	if dom != "*" {
		words, ok := cronList(dom, strconv.Itoa)
		if !ok {
			return "", false
		}
		parts = append(parts, "on day "+words+" of the month")
	}
	if dow != "*" {
		words, ok := cronList(dow, func(n int) string { return time.Weekday(n % 7).String() })
		if !ok {
			return "", false
		}
		parts = append(parts, "on "+words)
	}
	return strings.Join(parts, " or "), true
}

func cronRange(field string) (from, to int, ok bool) {
	a, b, found := strings.Cut(field, "-")
	if !found {
		return 0, 0, false
	}
	from, errA := strconv.Atoi(a)
	to, errB := strconv.Atoi(b)
	return from, to, errA == nil && errB == nil
}

// cronList names a list of numbers and ranges. Steps are not put in words.
func cronList(field string, name func(int) string) (string, bool) {
	if field == "*" {
		return "", true
	}
	var out []string
	for _, term := range strings.Split(field, ",") {
		if from, to, ok := cronRange(term); ok {
			out = append(out, name(from)+" through "+name(to))
			continue
		}
		n, err := strconv.Atoi(term)
		if err != nil {
			return "", false
		}
		out = append(out, name(n))
	}
	return joinWords(out), true
}

func joinWords(words []string) string {
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}
