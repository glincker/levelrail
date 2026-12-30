package main

import (
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/kit/cronexpr"
)

const (
	scheduleExamples = `"every 15 minutes", "weekdays at 9:30" or "monthly on the 1st at 2am", or a 5 field cron expression`
	// scheduleWordsHelp ends the help text of every flag that accepts words.
	scheduleWordsHelp = `, or words such as "weekdays at 9:30"`
)

var (
	scheduleEvery   = regexp.MustCompile(`^every (?:(\d+) )?(minute|hour)s?$`)
	scheduleMonthly = regexp.MustCompile(`^monthly on the (\d{1,2})(?:st|nd|rd|th)? at (.+)$`)
	scheduleClock   = regexp.MustCompile(`^(\d{1,2})(?::(\d{2}))? ?(am|pm)?$`)
	scheduleDays    = []string{"sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday"}
)

// scheduleToCron turns the supported plain phrases into cron. Anything that already reads
// as cron, a macro or a single unknown token is returned unchanged for the server to judge.
func scheduleToCron(input string) (string, error) {
	// ref: 8a23a7a0cf8d
	text := strings.ToLower(strings.Join(strings.Fields(input), " "))
	text = strings.ReplaceAll(text, ", ", ",")
	fields := strings.Fields(text)
	if len(fields) == 0 || strings.ContainsAny(fields[0][:1], "@*?0123456789") {
		return input, nil
	}
	if len(fields) == 1 && text != "hourly" {
		if _, ok := scheduleWeekdays(text); !ok && text != "daily" && text != "weekly" && text != "monthly" {
			return input, nil
		}
	}
	bad := fmt.Errorf("cannot read the schedule %q, try %s", input, scheduleExamples)
	if text == "hourly" {
		return "0 * * * *", nil
	}
	if m := scheduleEvery.FindStringSubmatch(text); m != nil {
		return scheduleInterval(input, m[1], m[2])
	}
	if m := scheduleMonthly.FindStringSubmatch(text); m != nil {
		day, _ := strconv.Atoi(m[1])
		if day < 1 || day > 28 {
			return "", fmt.Errorf("%q cannot be written as cron exactly, not every month has that day. Nearest: \"monthly on the 28th\" or \"monthly on the 1st\"", input)
		}
		h, mi, ok := scheduleTime(m[2])
		if !ok {
			return "", bad
		}
		return fmt.Sprintf("%d %d %d * *", mi, h, day), nil
	}
	days, at, found := strings.Cut(text, " at ")
	if !found {
		return "", bad
	}
	dow, ok := scheduleWeekdays(days)
	if days == "daily" || days == "every day" {
		dow, ok = "*", true
	}
	h, mi, timeOK := scheduleTime(at)
	if !ok || !timeOK {
		return "", bad
	}
	return fmt.Sprintf("%d %d * * %s", mi, h, dow), nil
}

// scheduleInterval accepts only steps that divide the hour or the day evenly.
func scheduleInterval(input, count, unit string) (string, error) {
	n := 1
	if count != "" {
		n, _ = strconv.Atoi(count)
	}
	valid := []int{1, 2, 3, 4, 5, 6, 10, 12, 15, 20, 30, 60}
	if unit == "hour" {
		valid = []int{1, 2, 3, 4, 6, 8, 12, 24}
	}
	i, exact := slices.BinarySearch(valid, n)
	if !exact {
		var near []string
		for _, j := range []int{i - 1, i} {
			if j >= 0 && j < len(valid) {
				near = append(near, fmt.Sprintf("\"every %d %ss\"", valid[j], unit))
			}
		}
		return "", fmt.Errorf("%q cannot be written as cron exactly. Nearest: %s", input, strings.Join(near, " or "))
	}
	switch {
	case unit == "minute" && n == 1:
		return "* * * * *", nil
	case unit == "minute" && n == 60, unit == "hour" && n == 1:
		return "0 * * * *", nil
	case unit == "minute":
		return fmt.Sprintf("*/%d * * * *", n), nil
	case n == 24:
		return "0 0 * * *", nil
	}
	return fmt.Sprintf("0 */%d * * *", n), nil
}

// scheduleWeekdays reads "weekdays", "weekends", "mondays", "every sunday" or "mon,wed,fri".
func scheduleWeekdays(text string) (string, bool) {
	switch text {
	case "weekdays":
		return "1-5", true
	case "weekends":
		return "0,6", true
	}
	var nums []int
	for _, part := range strings.Split(strings.TrimPrefix(text, "every "), ",") {
		n := slices.IndexFunc(scheduleDays, func(d string) bool { return part == d || part == d+"s" || part == d[:3] })
		if n < 0 {
			return "", false
		}
		nums = append(nums, n)
	}
	slices.Sort(nums)
	out := make([]string, 0, len(nums))
	for _, n := range slices.Compact(nums) {
		out = append(out, strconv.Itoa(n))
	}
	return strings.Join(out, ","), true
}

// scheduleTime reads "3am", "03:00" or "9"; without am or pm the hour is on the 24 hour clock.
func scheduleTime(text string) (hour, minute int, ok bool) {
	m := scheduleClock.FindStringSubmatch(text)
	if m == nil {
		return 0, 0, false
	}
	hour, _ = strconv.Atoi(m[1])
	minute, _ = strconv.Atoi(m[2])
	if m[3] != "" {
		if hour < 1 || hour > 12 {
			return 0, 0, false
		}
		hour %= 12
		if m[3] == "pm" {
			hour += 12
		}
	}
	return hour, minute, hour <= 23 && minute <= 59
}

// scheduleNote remembers what was typed so the result can be shown after the change.
// words equals cron when cron itself was typed.
type scheduleNote struct{ words, cron string }

// scheduleFromWords rewrites a schedule flag in place, so the server only ever sees cron.
func scheduleFromWords(flagName string, value *string) (scheduleNote, error) {
	cron, err := scheduleToCron(*value)
	if err != nil {
		return scheduleNote{}, newValidationError("--%s: %v", flagName, err)
	}
	if strings.TrimSpace(*value) == "" {
		*value = cron
		return scheduleNote{}, nil
	}
	note := scheduleNote{words: *value, cron: cron}
	*value = cron
	return note, nil
}

// print says what was saved and when it next runs, on stderr so machine output stays clean.
func (n scheduleNote) print(w io.Writer, zone string) {
	if n.words == "" {
		return
	}
	n.printAt(w, zone, time.Now())
}

func (n scheduleNote) printAt(w io.Writer, zone string, now time.Time) {
	if zone == "" {
		zone = "UTC"
	}
	line := fmt.Sprintf("schedule: %s = %q (%s)", n.words, n.cron, zone)
	if n.words == n.cron {
		line = fmt.Sprintf("schedule: %q (%s)", n.cron, zone)
	}
	sched, serr := cronexpr.Parse(n.cron)
	loc, lerr := time.LoadLocation(zone)
	if serr == nil && lerr == nil {
		if next := cronexpr.NextInLocation(sched, now, loc); !next.IsZero() {
			line += ", next run " + next.In(loc).Format("Mon 2 Jan 15:04")
		}
	}
	_, _ = fmt.Fprintln(w, line)
}
