package dbstats

import "testing"

func TestParseMemoryInfo(t *testing.T) {
	t.Parallel()
	got, err := parseMemoryInfo("# Memory\r\nused_memory:1024\r\nused_memory_human:1K\r\nmaxmemory:2048\r\n")
	if err != nil || len(got) != 2 || got[0].Value != 1024 || got[1].Value != 2048 {
		t.Fatalf("parseMemoryInfo = %+v, %v", got, err)
	}
	if _, err := parseMemoryInfo("NOAUTH Authentication required."); err == nil {
		t.Fatal("want an error for output without memory fields")
	}
}
