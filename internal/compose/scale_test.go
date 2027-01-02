package compose

import (
	"strings"
	"testing"
)

func TestToDesiredServicesScale(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		want    int
		wantErr bool
	}{
		{name: "scale alone", body: "    scale: 3\n", want: 3},
		{name: "quoted scale", body: "    scale: \"2\"\n", want: 2},
		{name: "default from interpolation", body: "    scale: ${N:-4}\n", want: 4},
		{name: "zero is refused", body: "    scale: 0\n", wantErr: true},
		{name: "matching deploy.replicas", body: "    scale: 2\n    deploy:\n      replicas: 2\n", want: 2},
		{name: "conflicting deploy.replicas", body: "    scale: 2\n    deploy:\n      replicas: 3\n", wantErr: true},
		{name: "negative", body: "    scale: -1\n", wantErr: true},
		{name: "not a number", body: "    scale: many\n", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := Parse([]byte("services:\n  m:\n    image: x:1\n" + tt.body))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if len(f.Unsupported) != 0 {
				t.Fatalf("unsupported = %+v, want none", f.Unsupported)
			}
			got, _, err := ToDesiredServices("app", f)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil && got[0].Replicas != tt.want {
				t.Fatalf("replicas = %d, want %d", got[0].Replicas, tt.want)
			}
		})
	}
}

// A scale: built from a variable must not put its value into the refusal.
func TestScaleErrorsNeverQuoteTheValue(t *testing.T) {
	for name, value := range map[string]string{"text": "hunter2", "negative": "-7391", "disagrees": "7391"} {
		svc := Service{Scale: "${S:-1}", Deploy: &Deploy{Replicas: 2}}
		_, err := replicasForService(svc, map[string]string{"S": value})
		if err == nil || strings.Contains(err.Error(), value) {
			t.Errorf("%s: err = %v, want a refusal without %q", name, err, value)
		}
	}
}
