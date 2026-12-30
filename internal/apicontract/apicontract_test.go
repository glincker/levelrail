package apicontract

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func same(s string) string { return s }

// letters names a path without digits, which MaskPathIDs would read as an identifier.
func letters(i int) string {
	const abc = "abcdefghijklmnopqrstuvwxyz"
	return string([]byte{abc[i/26%26], abc[i%26]})
}

// sharedSchemaDocument has many operations that all use one schema with many required fields.
func sharedSchemaDocument(operations, fields int) []byte {
	paths, required := make([]string, operations), make([]string, fields)
	for i := range paths {
		paths[i] = fmt.Sprintf(`"/p/x%s":{"post":{"requestBody":{"required":true,"content":{"application/json":{"schema":{"$ref":"#/components/schemas/Big"}}}}}}`, letters(i))
	}
	for i := range required {
		required[i] = fmt.Sprintf(`"field_%d"`, i)
	}
	return []byte(`{"openapi":"3.0.0","paths":{` + strings.Join(paths, ",") +
		`},"components":{"schemas":{"Big":{"required":[` + strings.Join(required, ",") + `]}}}}`)
}

func TestParse_SharedSchemaStaysWithinLimits(t *testing.T) {
	t.Parallel()
	const operations, fields, maxNames = 500, 1000, 5000
	calls := 0
	clean := func(s string) string { calls++; return s }

	c, err := Parse(context.Background(), sharedSchemaDocument(operations, fields), Limits{MaxOperations: 1000, MaxRequired: 2000, MaxNames: maxNames}, clean)

	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, o := range c.Operations {
		total += len(o.Required)
	}
	if len(c.Operations) != operations || total != maxNames {
		t.Errorf("operations = %d, names = %d, want %d and %d", len(c.Operations), total, operations, maxNames)
	}
	if !c.Partial() || c.Truncated {
		t.Errorf("partial = %v, truncated = %v, want only names marked as cut", c.Partial(), c.Truncated)
	}
	if calls > 2*operations+fields {
		t.Errorf("clean ran %d times, the shared schema was not read once", calls)
	}
}

func TestParse_LimitsPerDocumentAndOperation(t *testing.T) {
	t.Parallel()
	c, err := Parse(context.Background(), sharedSchemaDocument(5, 10), Limits{MaxOperations: 2, MaxRequired: 3, MaxNames: 100}, same)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Operations) != 2 || !c.Truncated {
		t.Fatalf("operations = %d, truncated = %v", len(c.Operations), c.Truncated)
	}
	if o := c.Operations[0]; len(o.Required) != 3 || !o.RequiredTruncated {
		t.Errorf("operation = %+v", o)
	}
}

func TestParse_StopsWhenTheContextEnds(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Parse(ctx, sharedSchemaDocument(1, 1), Limits{MaxOperations: 1, MaxRequired: 1, MaxNames: 1}, same)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want canceled", err)
	}
}

func TestParse_MasksTokenPathsAndMergesThem(t *testing.T) {
	t.Parallel()
	raw := `{"openapi":"3.0.0","paths":{
		"/hook/9f86d081884c7d659a2feaa0/run":{"get":{}},
		"/hook/60303ae22b998861bce3b28f/run":{"get":{}},
		"/users/{userId}/orders":{"get":{}}}}`
	c, err := Parse(context.Background(), []byte(raw), Limits{MaxOperations: 10, MaxRequired: 10, MaxNames: 10}, same)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, o := range c.Operations {
		got = append(got, o.Path)
	}
	if want := []string{"/hook/:id/run", "/users/{userId}/orders"}; !slices.Equal(got, want) {
		t.Fatalf("paths = %q, want %q", got, want)
	}
}

func TestDiff_CutSideProvesNothingMissing(t *testing.T) {
	t.Parallel()
	op := func(cut bool, required ...string) Contract {
		return Contract{Operations: []Operation{{Method: "POST", Path: "/a", Required: required, RequiredTruncated: cut}}}
	}
	if got := Diff(op(true, "body"), op(false, "body", "body:x")); len(got) != 0 {
		t.Errorf("cut old side: %+v", got)
	}
	if got := Diff(op(false, "body", "body:x"), op(true, "body")); len(got) != 0 {
		t.Errorf("cut new side: %+v", got)
	}
	if got := Diff(op(false, "body"), op(false, "body", "body:x")); len(got) != 1 || got[0].Kind != RequiredAdded || !got[0].Breaking {
		t.Errorf("complete sides: %+v", got)
	}
	if got := Diff(op(false), Contract{Truncated: true}); len(got) != 0 {
		t.Errorf("cut operations: %+v", got)
	}
}
