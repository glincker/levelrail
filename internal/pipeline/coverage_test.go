package pipeline

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func parseCoverageFixtures(t *testing.T, names ...string) (*store.PipelineCoverage, []error) {
	t.Helper()
	b := &reportBuilder{rep: &store.PipelineTestReport{}}
	var errs []error
	for _, n := range names {
		data, err := os.ReadFile(filepath.Join("testdata", "coverage", n)) //nolint:gosec // fixture name from the test table
		if err != nil {
			t.Fatalf("read fixture: %v", err)
		}
		if err := b.parseCoverage(data); err != nil {
			errs = append(errs, err)
		}
	}
	return b.rep.Coverage, errs
}

func TestParseCoverageFormats(t *testing.T) {
	cases := []struct {
		file                    string
		format                  string
		covered, total, bc, btt int64
		percent                 float64
	}{
		{"cobertura.xml", "cobertura", 150, 200, 30, 60, 75},
		{"cobertura-old.xml", "cobertura", 2, 4, 0, 0, 50},
		{"jacoco.xml", "jacoco", 80, 100, 12, 16, 80},
		{"lcov.info", "lcov", 13, 20, 2, 4, 65},
		{"go.cover", "gocover", 7, 10, 0, 0, 70},
	}
	for _, c := range cases {
		cov, errs := parseCoverageFixtures(t, c.file)
		if len(errs) > 0 || cov == nil {
			t.Fatalf("%s: errs=%v cov=%v", c.file, errs, cov)
		}
		if cov.Format != c.format || cov.LinesCovered != c.covered || cov.LinesTotal != c.total ||
			cov.BranchesCovered != c.bc || cov.BranchesTotal != c.btt || cov.Percent != c.percent {
			t.Errorf("%s: got %+v", c.file, *cov)
		}
	}
}

func TestParseCoverageSumsFilesAndMixesFormats(t *testing.T) {
	cov, errs := parseCoverageFixtures(t, "lcov.info", "go.cover")
	if len(errs) > 0 {
		t.Fatalf("errs: %v", errs)
	}
	if cov.Format != "mixed" || cov.LinesCovered != 20 || cov.LinesTotal != 30 || cov.Percent != 66.7 {
		t.Fatalf("got %+v", *cov)
	}
}

func TestParseCoverageRefusesBadInput(t *testing.T) {
	if _, errs := parseCoverageFixtures(t, "dtd.xml"); len(errs) != 1 || !strings.Contains(errs[0].Error(), "document type") {
		t.Fatalf("a DTD must be refused, got %v", errs)
	}
	b := &reportBuilder{rep: &store.PipelineTestReport{}}
	for name, in := range map[string]string{
		"junit":     `<testsuite tests="1"/>`,
		"empty":     "",
		"prose":     "hello world",
		"zero":      "mode: set\n",
		"huge":      "SF:a\nLF:99999999999999999999\nLH:1\n",
		"truncated": `<coverage lines-valid="1"`,
	} {
		if err := b.parseCoverage([]byte(in)); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	if b.rep.Coverage != nil {
		t.Fatalf("rejected files must not create a summary: %+v", *b.rep.Coverage)
	}
}

func TestCoverageReportTypeValidates(t *testing.T) {
	src := "version: 1\njobs:\n  t:\n    image: golang:1.23\n    reports:\n      - type: coverage\n        path: coverage.out\n      - type: junit\n        path: r/*.xml\n    steps:\n      - run: go test ./...\n"
	if _, issues := Validate([]byte(src)); len(issues) > 0 {
		t.Fatalf("coverage report type should validate: %v", issues)
	}
	bad := strings.Replace(src, "type: coverage", "type: sarif", 1)
	if _, issues := Validate([]byte(bad)); len(issues) == 0 {
		t.Fatal("unknown report type must be refused")
	}
}
