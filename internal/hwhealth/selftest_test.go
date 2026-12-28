package hwhealth

import "testing"

func TestParseSelfTestLog(t *testing.T) {
	ata := `{"ata_smart_self_test_log":{"standard":{"table":[{"type":{"string":"Short offline"},"status":{"string":"Completed without error"}}]}}}`
	if got := parseSelfTestLog([]byte(ata)); got != "Short offline: Completed without error" {
		t.Errorf("ata = %q", got)
	}
	if got := parseSelfTestLog([]byte(`{}`)); got != "" {
		t.Errorf("empty = %q", got)
	}
}
