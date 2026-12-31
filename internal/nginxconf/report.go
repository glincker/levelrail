package nginxconf

import (
	"cmp"
	"fmt"
	"strings"
	"unicode"

	"github.com/glincker/levelrail/internal/lazyre"
)

// Report row statuses.
const (
	StatusMapped      = "mapped"
	StatusPartial     = "partial"
	StatusUnsupported = "unsupported"
)

// Row is the fate of one directive. It never carries argument values, which may be secrets.
type Row struct {
	File      string `json:"file"`
	Line      int    `json:"line"`
	Directive string `json:"directive"`
	Status    string `json:"status"`
	Target    string `json:"target,omitempty"`
	Note      string `json:"note,omitempty"`
}

// Report lists every directive read, plus warnings that deserve a look before applying.
type Report struct {
	// Source names the converted format in the heading, nginx when empty.
	Source   string   `json:"-"`
	Rows     []Row    `json:"rows"`
	Warnings []string `json:"warnings,omitempty"`
}

// Counts returns how many rows hold each status.
func (r Report) Counts() map[string]int {
	// ref: c79db9e4b3fd
	c := map[string]int{StatusMapped: 0, StatusPartial: 0, StatusUnsupported: 0}
	for _, row := range r.Rows {
		c[row.Status]++
	}
	return c
}

// Summary is the one line count.
func (r Report) Summary() string {
	c := r.Counts()
	return fmt.Sprintf("%d directives: %d mapped, %d partial, %d unsupported", len(r.Rows), c[StatusMapped], c[StatusPartial], c[StatusUnsupported])
}

// Markdown renders the report as a table.
func (r Report) Markdown() string {
	var b strings.Builder
	b.WriteString("# " + cmp.Or(r.Source, "nginx") + " import report\n\n" + r.Summary() + "\n\n")
	for _, w := range r.Warnings {
		b.WriteString("- Warning: " + cell(w) + "\n")
	}
	b.WriteString("\n| File | Line | Directive | Status | Target | Note |\n| --- | --- | --- | --- | --- | --- |\n")
	for _, x := range r.Rows {
		fmt.Fprintf(&b, "| %s | %d | %s | %s | %s | %s |\n", cell(x.File), x.Line, cell(x.Directive), x.Status, cell(x.Target), cell(x.Note))
	}
	return b.String()
}

func cell(s string) string { return strings.ReplaceAll(clean(s), "|", "\\|") }

// clean strips control characters so file content cannot drive a terminal.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
}

var directiveName = lazyre.New(`^[a-z][a-z0-9_]{0,63}$`)

func safeName(s string) string {
	if directiveName.MatchString(s) {
		return s
	}
	return "(unrecognized)"
}
