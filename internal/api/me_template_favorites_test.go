package api

import "testing"

func TestParseTemplateFavorites(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		ok   bool
	}{
		"empty":         {`{}`, true},
		"ids":           {`{"favorites":["ghost"],"recent":["n8n"]}`, true},
		"unknown field": {`{"other":1}`, false},
		"bad id":        {`{"recent":["../x"]}`, false},
		"not an object": {`[]`, false},
	} {
		doc, err := parseTemplateFavorites([]byte(tc.body))
		if (err == nil) != tc.ok {
			t.Errorf("%s: err = %v, want ok %v", name, err, tc.ok)
		}
		if tc.ok && (doc.Favorites == nil || doc.Recent == nil) {
			t.Errorf("%s: lists must encode as arrays", name)
		}
	}
}
