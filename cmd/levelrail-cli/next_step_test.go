package main

import (
	"encoding/json"
	"testing"
)

func TestWithNextKeepsResourceFields(t *testing.T) {
	cases := map[string]struct {
		value any
		want  string
	}{
		"fields": {struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}{"e1", "staging"}, `{"id":"e1","name":"staging","next":"lr x"}`},
		"empty object": {struct{}{}, `{"next":"lr x"}`},
		"not object":   {[]string{"a"}, `["a"]`},
	}
	for name, tc := range cases {
		got, err := json.Marshal(withNext{tc.value, "lr x"})
		if err != nil || string(got) != tc.want {
			t.Errorf("%s: got %s, %v, want %s", name, got, err, tc.want)
		}
	}
}

func TestNextCommandQuotesArguments(t *testing.T) {
	if got, want := nextCommand("lr", "databases", "status", "my db"), "lr databases status 'my db'"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
