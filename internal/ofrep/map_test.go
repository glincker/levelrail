package ofrep

import (
	"maps"
	"testing"
)

func TestParseContext(t *testing.T) {
	for _, tc := range []struct {
		name, body, code, key, env string
		attrs                      map[string]string
	}{
		{name: "full", body: `{"context":{"targetingKey":"u1","environment":"prod","plan":"pro","seats":12,"beta":true,"meta":{"a":1}}}`,
			key: "u1", env: "prod", attrs: map[string]string{"plan": "pro", "seats": "12", "beta": "true"}},
		{name: "empty context", body: `{"context":{}}`, attrs: map[string]string{}},
		{name: "not json", body: `nope`, code: CodeParseError},
		{name: "no context", body: `{}`, code: CodeInvalidContext},
		{name: "key not a string", body: `{"context":{"targetingKey":{}}}`, code: CodeInvalidContext},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, code, err := ParseContext([]byte(tc.body))
			if code != tc.code || (err != nil) != (tc.code != "") {
				t.Fatalf("code = %q, err = %v", code, err)
			}
			if got.TargetingKey != tc.key || got.Environment != tc.env || !maps.Equal(got.Attributes, tc.attrs) {
				t.Fatalf("context = %+v", got)
			}
		})
	}
}

func TestResultVariant(t *testing.T) {
	if got := Result("k", ReasonStatic, true); got.Variant != "on" || !got.Value {
		t.Fatalf("on = %+v", got)
	}
	if got := Result("k", ReasonDisabled, false); got.Variant != "off" || got.Value {
		t.Fatalf("off = %+v", got)
	}
}

func TestETagMatches(t *testing.T) {
	etag := ETag([]byte(`{"flags":[]}`))
	if etag == ETag([]byte(`{"flags":[1]}`)) {
		t.Fatal("different bodies share a tag")
	}
	for header, want := range map[string]bool{etag: true, "W/" + etag: true, `"x", ` + etag: true, `"x"`: false, "": false} {
		if got := Matches(header, etag); got != want {
			t.Errorf("Matches(%q) = %v, want %v", header, got, want)
		}
	}
}
