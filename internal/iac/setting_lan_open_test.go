package iac

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

func TestSettingLANOpenUnrestrictedNeverOnFromFiles(t *testing.T) {
	key := runtimesettings.KeyLANOpenAllowUnrestricted
	for value, ok := range map[string]bool{"value: true": false, `value: "true"`: false, `value: "1"`: false, "value: false": true, "reset: true": true} {
		docs, issues := ParseDocuments([]Source{{Name: "s.yaml", Data: []byte(settingDoc(key, value))}})
		if len(issues) == 0 {
			_, issues = Build(docs, Options{})
		}
		if (len(issues) == 0) != ok {
			t.Errorf("%s: issues %v", value, issues)
		}
	}
	f := newFake()
	f.route("GET", `/api/v1/settings/runtime`, func(_ []string, _ map[string]any) (any, error) {
		return map[string]any{"settings": []*runtimesettings.Setting{{Key: key, Source: runtimesettings.SourceSaved, Value: json.RawMessage(`true`)}}}, nil
	})
	out, err := Export(context.Background(), f, ExportOptions{Settings: true})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.Join(), key) || len(out.Warnings) != 1 {
		t.Fatalf("exported: %s %v", out.Join(), out.Warnings)
	}
}
