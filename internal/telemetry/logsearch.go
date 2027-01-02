package telemetry

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrInvalidLogSearch marks a log search expression that cannot be run.
var ErrInvalidLogSearch = errors.New("telemetry: invalid log search")

const (
	maxLogSearchLen   = 512
	maxLogSearchTerms = 24
)

const (
	tokTerm  = "term"
	tokOp    = "op"
	tokOpen  = "("
	tokClose = ")"
	tokStart = ""
)

// QuoteLogPhrase turns text into a search expression that matches it as one literal phrase.
func QuoteLogPhrase(text string) string {
	return `"` + strings.ReplaceAll(text, `"`, `""`) + `"`
}

// ValidateLogSearch reports whether query is a runnable search expression.
func ValidateLogSearch(query string) error {
	_, err := compileLogSearch(query)
	return err
}

type searchToken struct {
	kind   string
	value  string
	prefix bool
}

func isSearchSpace(r rune) bool { return r == ' ' || r == '\t' || r == '\n' }

func lexQuoted(rs []rune, i int) (string, int, error) {
	var b strings.Builder
	for i < len(rs) {
		if rs[i] == '"' {
			if i+1 < len(rs) && rs[i+1] == '"' {
				b.WriteRune('"')
				i += 2
				continue
			}
			return b.String(), i + 1, nil
		}
		b.WriteRune(rs[i])
		i++
	}
	return "", i, fmt.Errorf("%w: unbalanced quote", ErrInvalidLogSearch)
}

func lexWord(word string) ([]searchToken, error) {
	switch word {
	case "AND", "OR", "NOT":
		return []searchToken{{kind: tokOp, value: word}}, nil
	}
	var toks []searchToken
	if strings.HasPrefix(word, "-") && len(word) > 1 {
		toks = append(toks, searchToken{kind: tokOp, value: "NOT"})
		word = word[1:]
	}
	prefix := strings.HasSuffix(word, "*")
	word = strings.TrimRight(word, "*")
	if word == "" {
		return nil, fmt.Errorf("%w: put * after a word, for example err*", ErrInvalidLogSearch)
	}
	return append(toks, searchToken{kind: tokTerm, value: word, prefix: prefix}), nil
}

func lexLogSearch(query string) ([]searchToken, error) {
	var toks []searchToken
	rs := []rune(query)
	for i := 0; i < len(rs); {
		c := rs[i]
		switch {
		case isSearchSpace(c):
			i++
		case c == '(' || c == ')':
			toks = append(toks, searchToken{kind: string(c)})
			i++
		case c == '"':
			phrase, next, err := lexQuoted(rs, i+1)
			if err != nil {
				return nil, err
			}
			t := searchToken{kind: tokTerm, value: phrase}
			i = next
			if i < len(rs) && rs[i] == '*' {
				t.prefix = true
				i++
			}
			toks = append(toks, t)
		default:
			start := i
			for i < len(rs) && !isSearchSpace(rs[i]) && rs[i] != '(' && rs[i] != ')' && rs[i] != '"' {
				i++
			}
			ws, err := lexWord(string(rs[start:i]))
			if err != nil {
				return nil, err
			}
			toks = append(toks, ws...)
		}
	}
	return toks, nil
}

func searchErr(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidLogSearch, fmt.Sprintf(format, args...))
}

// compileLogSearch converts the operator syntax (quoted phrases, word*,
// AND, OR, NOT, -word, parentheses) into an FTS5 MATCH expression. Every
// term is quoted so characters FTS5 treats specially cannot cause a syntax error.
func compileLogSearch(query string) (string, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return "", nil
	}
	if len(query) > maxLogSearchLen {
		return "", searchErr("longer than %d characters", maxLogSearchLen)
	}
	toks, err := lexLogSearch(query)
	if err != nil {
		return "", err
	}
	var (
		out   []string
		depth int
		terms int
		last  = tokStart
	)
	hasOperand := func() bool { return last == tokTerm || last == tokClose }
	for _, t := range toks {
		switch t.kind {
		case tokTerm:
			terms++
			if terms > maxLogSearchTerms {
				return "", searchErr("more than %d terms", maxLogSearchTerms)
			}
			if hasOperand() {
				out = append(out, "AND")
			}
			s := QuoteLogPhrase(t.value)
			if t.prefix {
				s += "*"
			}
			out = append(out, s)
		case tokOp:
			if t.value == "NOT" {
				if !hasOperand() {
					return "", searchErr("NOT needs a term before it, for example error NOT timeout")
				}
			} else if !hasOperand() {
				return "", searchErr("%s needs a term before it", t.value)
			}
			out = append(out, t.value)
		case tokOpen:
			if hasOperand() {
				out = append(out, "AND")
			}
			depth++
			out = append(out, "(")
		case tokClose:
			depth--
			if depth < 0 || !hasOperand() {
				return "", searchErr("unbalanced parentheses")
			}
			out = append(out, ")")
		}
		last = t.kind
	}
	switch {
	case depth != 0:
		return "", searchErr("unbalanced parentheses")
	case last == tokOp:
		return "", searchErr("search ends with an operator")
	case terms == 0:
		return "", searchErr("no search term")
	}
	return strings.Join(out, " "), nil
}

// LogLevelUnknown counts lines that carry no detectable level.
const LogLevelUnknown = "unknown"

// LogVolumeBucket is one time slice of a log volume histogram.
type LogVolumeBucket struct {
	Start  time.Time
	Total  int
	Levels map[string]int
}

// LogVolume counts lines per time bucket and level.
type LogVolume struct {
	Step    time.Duration
	Buckets []LogVolumeBucket
}

var logVolumeSteps = []time.Duration{
	time.Second, 5 * time.Second, 10 * time.Second, 30 * time.Second,
	time.Minute, 5 * time.Minute, 10 * time.Minute, 15 * time.Minute, 30 * time.Minute,
	time.Hour, 3 * time.Hour, 6 * time.Hour, 12 * time.Hour, 24 * time.Hour,
}

// LogVolumeStep picks the smallest round bucket size that covers window in at most maxBuckets.
func LogVolumeStep(window time.Duration, maxBuckets int) time.Duration {
	if maxBuckets < 1 {
		maxBuckets = 1
	}
	need := func(step time.Duration) int64 { return int64((window + step - 1) / step) }
	for _, step := range logVolumeSteps {
		if need(step) <= int64(maxBuckets) {
			return step
		}
	}
	day := 24 * time.Hour
	days := (need(day) + int64(maxBuckets) - 1) / int64(maxBuckets)
	return time.Duration(days) * day
}

// NewLogVolume lays out empty buckets covering from to to.
func NewLogVolume(from, to time.Time, maxBuckets int) *LogVolume {
	window := to.Sub(from)
	v := &LogVolume{Step: LogVolumeStep(window, maxBuckets)}
	for start := from; start.Before(to); start = start.Add(v.Step) {
		v.Buckets = append(v.Buckets, LogVolumeBucket{Start: start, Levels: map[string]int{}})
	}
	return v
}

// Add counts one line; a line outside the window is ignored.
func (v *LogVolume) Add(e LogEntry) {
	if len(v.Buckets) == 0 || e.Timestamp.Before(v.Buckets[0].Start) {
		return
	}
	i := int(e.Timestamp.Sub(v.Buckets[0].Start) / v.Step)
	// The window end is inclusive, so a line exactly on it lands in the last bucket.
	i = min(i, len(v.Buckets)-1)
	level := ClassifyLevel(e)
	if level == "" {
		level = LogLevelUnknown
	}
	v.Buckets[i].Total++
	v.Buckets[i].Levels[level]++
}
