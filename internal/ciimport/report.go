package ciimport

import (
	"fmt"
	"strings"
	"unicode"
)

// Status says how faithfully one construct was converted.
type Status string

// Report statuses.
const (
	StatusMapped      Status = "mapped"
	StatusPartial     Status = "partial"
	StatusUnsupported Status = "unsupported"
)

// Row accounts for one source construct.
type Row struct {
	File      string `json:"file"`
	Line      int    `json:"line"`
	Construct string `json:"construct"`
	Status    Status `json:"status"`
	Note      string `json:"note,omitempty"`
}

// Report lists every construct and the secrets the pipelines expect, by name.
type Report struct {
	Source  string   `json:"source"`
	Rows    []Row    `json:"rows"`
	Secrets []string `json:"secrets"`
}

// Counts tallies rows per status.
func (r Report) Counts() map[Status]int {
	// ref: 6d3abd110ae6
	out := map[Status]int{}
	for _, row := range r.Rows {
		out[row.Status]++
	}
	return out
}

// Summary is a one line tally.
func (r Report) Summary() string {
	c := r.Counts()
	return fmt.Sprintf("%d mapped, %d partial, %d unsupported", c[StatusMapped], c[StatusPartial], c[StatusUnsupported])
}

// Markdown renders the report.
func (r Report) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Import report (%s)\n\n%s\n\n", r.Source, r.Summary())
	if len(r.Secrets) > 0 {
		fmt.Fprintf(&b, "Secrets to create on the app: %s\n\n", strings.Join(r.Secrets, ", "))
	}
	b.WriteString("| Location | Construct | Status | Note |\n| --- | --- | --- | --- |\n")
	cell := strings.NewReplacer("|", `\|`, "`", "'", "<", "&lt;")
	for _, row := range r.Rows {
		fmt.Fprintf(&b, "| %s:%d | %s | %s | %s |\n", cell.Replace(clean(row.File)), row.Line, cell.Replace(row.Construct), row.Status, cell.Replace(row.Note))
	}
	return b.String()
}

// clean strips control characters from input text before it is shown.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	if rs := []rune(s); len(rs) > 240 {
		return string(rs[:240]) + "..."
	}
	return s
}
