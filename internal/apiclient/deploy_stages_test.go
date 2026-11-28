package apiclient

import (
	"encoding/json"
	"testing"
)

func TestDeployStagesDecodeAdditiveFields(t *testing.T) {
	var s DeployStages
	body := `{"driver":"buildkit","capabilities":{"stage_events":true,"platforms":["linux/amd64"]},"stages":[{"stage":"build","cache_state":"unknown"}]}`
	if err := json.Unmarshal([]byte(body), &s); err != nil {
		t.Fatal(err)
	}
	if s.Driver != "buildkit" || s.Capabilities == nil || !s.Capabilities.StageEvents || s.Stages[0].CacheState != "unknown" {
		t.Fatalf("decoded wrong: %+v", s)
	}
}

func TestDeployStagesDecodeOldServer(t *testing.T) {
	var s DeployStages
	if err := json.Unmarshal([]byte(`{"stages":[{"stage":"build","cache":"hit"}]}`), &s); err != nil {
		t.Fatal(err)
	}
	if s.Driver != "" || s.Capabilities != nil || s.Stages[0].CacheState != "" {
		t.Fatalf("fields should be absent: %+v", s)
	}
}
