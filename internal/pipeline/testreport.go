package pipeline

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/glincker/levelrail/internal/store"
)

// ReportJUnit is the JUnit XML test report type; ReportCoverage is in coverage.go.
const ReportJUnit = "junit"

// ReportSpec declares test report files a job leaves in its workspace.
type ReportSpec struct {
	Type string `yaml:"type" json:"type"`
	// Path is workspace relative; wildcards are allowed in the file name only.
	Path string `yaml:"path" json:"path"`
}

// TestReportLimits bound what is read from one job's reports.
type TestReportLimits struct {
	MaxBytes    int64
	MaxFiles    int
	MaxCases    int
	MaxFailures int
	History     store.PipelineTestHistoryLimits
}

// DefaultTestReportLimits apply when no setting is wired.
var DefaultTestReportLimits = TestReportLimits{MaxBytes: 8 << 20, MaxFiles: 100, MaxCases: 20000, MaxFailures: 50,
	History: store.PipelineTestHistoryLimits{MaxCases: 5000, KeepRuns: 30, MaxRows: 100000, MaxTotalRows: 500000}}

// Structural bounds of the stored text and of the XML tree.
const (
	maxReportName    = 300
	maxReportMessage = 1000
	maxReportDetail  = 4000
	maxReportDepth   = 64
)

var errReportDirective = errors.New("document type declarations are not allowed")

// splitReportPath validates a report path and returns its literal directory and file pattern.
func splitReportPath(p string) (dir, pattern string, err error) {
	// ref: a9bb013d96be
	// Wildcards are masked so the shared workspace confinement rules apply to the rest.
	if _, err := cleanArtifactPath(strings.NewReplacer("*", "_", "?", "_", "[", "_").Replace(p)); err != nil {
		return "", "", errors.New("report path must name a file inside the workspace, relative with no parent segments")
	}
	clean := path.Clean(p)
	dir, pattern = path.Split(clean)
	dir = strings.TrimSuffix(dir, "/")
	if hasWildcard(dir) {
		return "", "", errors.New("wildcards are allowed in the file name only")
	}
	if _, err := path.Match(pattern, ""); err != nil {
		return "", "", errors.New("invalid file name pattern")
	}
	if dir == "" && hasWildcard(pattern) {
		return "", "", errors.New("a wildcard needs a directory, for example reports/*.xml")
	}
	return dir, pattern, nil
}

func hasWildcard(s string) bool { return strings.ContainsAny(s, `*?[\`) }

// junitCase is a test case while its element is open.
type junitCase struct {
	suite, class, name string
	kind, message      string
	detail             bytes.Buffer
	skipped, retried   bool
	seconds            float64
	depth              int
}

// junitSuite is a test suite while its element is open.
type junitSuite struct {
	name string
	// declared is the failures plus errors the suite claims, before how many failed cases preceded it.
	declared, before int
}

func (b *reportBuilder) openSuite(t xml.StartElement) junitSuite {
	s := junitSuite{before: len(b.failing)}
	// The root groups suites; its name is not a suite name.
	if t.Name.Local == "testsuite" {
		s.name = attr(t, "name")
	}
	for _, name := range []string{"failures", "errors"} {
		v := strings.TrimSpace(attr(t, name))
		if v == "" {
			continue
		}
		n, err := strconv.ParseUint(v, 10, 31)
		if err != nil {
			b.unreliable = true
			continue
		}
		s.declared += int(n)
	}
	return s
}

// reportBuilder accumulates counts and redacted failures across files.
type reportBuilder struct {
	rep  *store.PipelineTestReport
	lim  TestReportLimits
	mask func(string) string
	// withhold drops failure text when it cannot be redacted reliably.
	withhold bool
	seconds  float64
	// history collects every case for the per test history.
	history bool
	cases   []store.PipelineTestCase
	// failing lists every failed or errored test, for muting.
	failing []testID
	// unreliable marks reports that cannot show every failure of the step.
	unreliable bool
}

// parseJUnit reads one document. Entities are never defined or expanded, and a DTD is refused.
func (b *reportBuilder) parseJUnit(data []byte) error {
	d := xml.NewDecoder(bytes.NewReader(data))
	var suites []junitSuite
	rooted := false
	var cur *junitCase
	depth, capture := 0, 0
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			if !rooted {
				return errors.New("no testsuite root element")
			}
			return nil
		}
		if err != nil {
			return errors.New("not well formed XML")
		}
		switch t := tok.(type) {
		case xml.Directive:
			return errReportDirective
		case xml.StartElement:
			depth++
			// A suite level error names no test, so no mute can account for it.
			if cur == nil && (t.Name.Local == "failure" || t.Name.Local == "error") {
				b.unreliable = true
			}
			if depth > maxReportDepth {
				return errors.New("XML is nested too deeply")
			}
			switch t.Name.Local {
			case "testsuite", "testsuites":
				rooted = rooted || depth == 1
				suites = append(suites, b.openSuite(t))
			case "testcase":
				if b.rep.Total >= b.lim.MaxCases {
					b.rep.Truncated = true
					return nil
				}
				cur = &junitCase{class: attr(t, "classname"), name: attr(t, "name"), depth: depth}
				if len(suites) > 0 {
					cur.suite = suites[len(suites)-1].name
				}
				if s, perr := strconv.ParseFloat(attr(t, "time"), 64); perr == nil && s > 0 && s < math.MaxInt32 {
					b.seconds += s
					cur.seconds = s
				}
			case "failure", "error":
				if cur != nil && depth == cur.depth+1 && cur.kind == "" {
					cur.kind, cur.message, capture = t.Name.Local, attr(t, "message"), depth
				}
			case "flakyFailure", "flakyError":
				if cur != nil && depth == cur.depth+1 {
					cur.retried = true
				}
			case "skipped":
				if cur != nil && depth == cur.depth+1 {
					cur.skipped = true
				}
			}
		case xml.CharData:
			if capture > 0 && cur != nil {
				cur.detail.Write(t)
			}
		case xml.EndElement:
			if capture == depth {
				capture = 0
			}
			switch {
			case (t.Name.Local == "testsuite" || t.Name.Local == "testsuites") && len(suites) > 0:
				// A failure the suite counts but no case shows cannot be matched to a mute.
				s := suites[len(suites)-1]
				b.unreliable = b.unreliable || s.declared > len(b.failing)-s.before
				suites = suites[:len(suites)-1]
			case cur != nil && depth == cur.depth:
				b.add(cur)
				cur = nil
			}
			depth--
		}
	}
}

func (b *reportBuilder) add(c *junitCase) {
	b.rep.Total++
	b.rep.DurationMS = int64(math.Min(b.seconds*1000, math.MaxInt64/2))
	status := store.TestPassed
	switch c.kind {
	case "failure":
		b.rep.Failed++
		status = store.TestFailed
	case "error":
		b.rep.Errored++
		status = store.TestErrored
	default:
		if c.skipped {
			b.rep.Skipped++
			status = store.TestSkipped
		}
	}
	b.remember(c, status)
	if c.kind == "" {
		return
	}
	id := testID{b.clean(c.suite, maxReportName), b.clean(c.class, maxReportName), b.clean(c.name, maxReportName)}
	b.unreliable = b.unreliable || id.name == ""
	b.failing = append(b.failing, id)
	if len(b.rep.Failures) >= b.lim.MaxFailures {
		return
	}
	f := store.PipelineTestFailure{Suite: b.clean(c.suite, maxReportName), Class: b.clean(c.class, maxReportName), Name: b.clean(c.name, maxReportName), Kind: c.kind}
	if !b.withhold {
		f.Message = b.clean(c.message, maxReportMessage)
		f.Detail = b.clean(strings.TrimSpace(c.detail.String()), maxReportDetail)
	}
	b.rep.Failures = append(b.rep.Failures, f)
}

func (b *reportBuilder) remember(c *junitCase, status string) {
	if !b.history || c.name == "" {
		return
	}
	b.cases = append(b.cases, store.PipelineTestCase{
		Suite: b.clean(c.suite, maxReportName), Class: b.clean(c.class, maxReportName), Name: b.clean(c.name, maxReportName),
		Status: status, Mixed: c.retried, DurationMS: int64(math.Min(c.seconds*1000, math.MaxInt64/2)),
	})
}

// clean masks the raw and the normalized text, since either form can hide a secret from the other,
// then masks again after truncating.
func (b *reportBuilder) clean(s string, limit int) string {
	s = b.mask(s)
	s = b.mask(strings.Map(dropInvisible, s))
	if len(s) > limit {
		cut := limit
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = b.mask(s[:cut]) + "..."
	}
	return s
}

// dropInvisible removes control and format characters, which would otherwise split a secret.
func dropInvisible(r rune) rune {
	if r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
		return -1
	}
	return r
}

func (b *reportBuilder) warn(file, msg string) {
	if len(b.rep.Warnings) < b.lim.MaxFiles {
		b.rep.Warnings = append(b.rep.Warnings, b.clean(fmt.Sprintf("%s: %s", file, msg), maxReportName*2))
	}
}

func attr(e xml.StartElement, name string) string {
	for _, a := range e.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}
