package spec

import (
	"testing"

	"gopkg.in/yaml.v3"
)

func TestAppFromBecomesAToken(t *testing.T) {
	for from, want := range map[string]EnvVar{
		"apps.api.url":          {Value: "${apps.api.url}"},
		"apps.api.internal_url": {Value: "${apps.api.internal_url}"},
		"postgres.main.url":     {From: "postgres.main.url"},
		"apps.api.host":         {From: "apps.api.host"},
	} {
		var got EnvVar
		if err := yaml.Unmarshal([]byte("{ from: "+from+" }"), &got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s = %+v, want %+v", from, got, want)
		}
	}
}
