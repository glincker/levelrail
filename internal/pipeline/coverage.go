package pipeline

import (
	"bufio"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// ReportCoverage is a coverage summary report. Cobertura and JaCoCo XML, LCOV
// and Go cover profiles are told apart by content.
const ReportCoverage = "coverage"

// maxCoverageCount rejects counters that cannot be real.
const maxCoverageCount = int64(1) << 40

var errCoverageFormat = errors.New("not a recognised coverage format (Cobertura, JaCoCo, LCOV or Go cover profile)")

// parseCoverage adds one file's totals to the run's coverage summary.
func (b *reportBuilder) parseCoverage(data []byte) error {
	// ref: 981e13feeb14
	var c store.PipelineCoverage
	var err error
	switch trimmed := bytes.TrimSpace(data); {
	case bytes.HasPrefix(trimmed, []byte("<")):
		c, err = parseCoverageXML(trimmed)
	case bytes.HasPrefix(trimmed, []byte("mode:")):
		c, err = parseGoCoverProfile(trimmed)
	default:
		c, err = parseLCOV(trimmed)
	}
	if err != nil {
		return err
	}
	cov := b.rep.Coverage
	if cov == nil {
		b.rep.Coverage = &c
		cov = b.rep.Coverage
	} else {
		if cov.Format != c.Format {
			cov.Format = "mixed"
		}
		cov.LinesCovered += c.LinesCovered
		cov.LinesTotal += c.LinesTotal
		cov.BranchesCovered += c.BranchesCovered
		cov.BranchesTotal += c.BranchesTotal
	}
	cov.Percent = coveragePercent(cov.LinesCovered, cov.LinesTotal)
	return nil
}

func coveragePercent(covered, total int64) float64 {
	if total <= 0 {
		return 0
	}
	return math.Round(float64(covered)*1000/float64(total)) / 10
}

func countAttr(e xml.StartElement, name string) (int64, bool) {
	v := attr(e, name)
	if v == "" {
		return 0, false
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 || n > maxCoverageCount {
		return 0, false
	}
	return n, true
}

// parseCoverageXML reads the totals of a Cobertura or JaCoCo document. DTDs are refused.
func parseCoverageXML(data []byte) (store.PipelineCoverage, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	var c store.PipelineCoverage
	var path []string
	var lineHits, lineTotal int64
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return c, errors.New("not well formed XML")
		}
		switch t := tok.(type) {
		case xml.Directive:
			return c, errReportDirective
		case xml.StartElement:
			if len(path) >= maxReportDepth {
				return c, errors.New("XML is nested too deeply")
			}
			name := t.Name.Local
			if len(path) == 0 {
				switch name {
				case "coverage":
					c.Format = "cobertura"
				case "report":
					c.Format = "jacoco"
				default:
					return c, errCoverageFormat
				}
			}
			switch {
			case c.Format == "cobertura" && len(path) == 0:
				if n, ok := countAttr(t, "lines-valid"); ok {
					c.LinesTotal = n
					c.LinesCovered, _ = countAttr(t, "lines-covered")
				}
				if n, ok := countAttr(t, "branches-valid"); ok {
					c.BranchesTotal = n
					c.BranchesCovered, _ = countAttr(t, "branches-covered")
				}
			case c.Format == "cobertura" && name == "line" && len(path) > 1 && path[len(path)-1] == "lines" && path[len(path)-2] == "class":
				lineTotal++
				if n, ok := countAttr(t, "hits"); ok && n > 0 {
					lineHits++
				}
			case c.Format == "jacoco" && name == "counter" && len(path) == 1:
				missed, _ := countAttr(t, "missed")
				covered, _ := countAttr(t, "covered")
				switch attr(t, "type") {
				case "LINE":
					c.LinesCovered, c.LinesTotal = covered, covered+missed
				case "BRANCH":
					c.BranchesCovered, c.BranchesTotal = covered, covered+missed
				}
			}
			path = append(path, name)
		case xml.EndElement:
			if len(path) > 0 {
				path = path[:len(path)-1]
			}
		}
	}
	if c.Format == "" {
		return c, errCoverageFormat
	}
	// Older Cobertura files carry only rates, so count the line elements.
	if c.Format == "cobertura" && c.LinesTotal == 0 && lineTotal > 0 {
		c.LinesCovered, c.LinesTotal = lineHits, lineTotal
	}
	if c.LinesTotal == 0 && c.BranchesTotal == 0 {
		return c, errors.New("no coverage counters found")
	}
	return c, nil
}

// parseLCOV sums the LF/LH and BRF/BRH records of an lcov.info file.
func parseLCOV(data []byte) (store.PipelineCoverage, error) {
	c := store.PipelineCoverage{Format: "lcov"}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	seen := false
	for sc.Scan() {
		key, val, ok := strings.Cut(strings.TrimSpace(sc.Text()), ":")
		if !ok {
			continue
		}
		n, err := strconv.ParseInt(val, 10, 64)
		if err != nil || n < 0 || n > maxCoverageCount {
			if key == "SF" {
				seen = true
			}
			continue
		}
		switch key {
		case "LF":
			c.LinesTotal += n
		case "LH":
			c.LinesCovered += n
		case "BRF":
			c.BranchesTotal += n
		case "BRH":
			c.BranchesCovered += n
		}
	}
	if err := sc.Err(); err != nil {
		return c, errors.New("line too long for an lcov file")
	}
	if c.LinesTotal == 0 && c.BranchesTotal == 0 {
		if seen {
			return c, errors.New("no coverage counters found")
		}
		return c, errCoverageFormat
	}
	return c, nil
}

// parseGoCoverProfile counts statements from a `go test -coverprofile` file.
func parseGoCoverProfile(data []byte) (store.PipelineCoverage, error) {
	c := store.PipelineCoverage{Format: "gocover"}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "mode:") {
			continue
		}
		f := strings.Fields(line)
		if len(f) != 3 {
			continue
		}
		stmts, err1 := strconv.ParseInt(f[1], 10, 64)
		count, err2 := strconv.ParseInt(f[2], 10, 64)
		if err1 != nil || err2 != nil || stmts < 0 || stmts > maxCoverageCount {
			continue
		}
		c.LinesTotal += stmts
		if count > 0 {
			c.LinesCovered += stmts
		}
	}
	if err := sc.Err(); err != nil {
		return c, errors.New("line too long for a cover profile")
	}
	if c.LinesTotal == 0 {
		return c, errors.New("no coverage counters found")
	}
	return c, nil
}
