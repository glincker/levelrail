package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/quota"
	"github.com/glincker/levelrail/internal/store"
)

func TestValidateServiceResources_DockerMemory(t *testing.T) {
	const mib = 1 << 20
	res := func(mem, swap int64) *store.ServiceResources {
		return &store.ServiceResources{MemoryBytes: mem * mib, SwapMemoryBytes: swap * mib}
	}
	cases := []struct {
		name         string
		next, stored *store.ServiceResources
		wantErr      string
	}{
		{"swap below memory", res(512, 256), nil, "swap_memory_bytes"},
		{"memory under 6 MiB", res(5, 0), nil, "memory_bytes"},
		{"swap equals memory", res(512, 512), nil, ""},
		{"unchanged bad pair", res(512, 256), res(512, 256), ""},
		{"unchanged low memory", res(5, 0), res(5, 0), ""},
		{"memory raised past stored swap", res(1024, 768), res(512, 768), "swap_memory_bytes"},
	}
	for _, c := range cases {
		err := validateServiceResourcesChange(c.next, c.stored)
		if (c.wantErr == "" && err != nil) || (c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr))) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.wantErr)
		}
	}
}

func TestResourcesWith_KeepsSwapHeadroom(t *testing.T) {
	cases := []struct{ mem, swap, to, want int64 }{
		{512, 768, 1024, 1280},
		{512, 0, 1024, 0},
		{512, 256, 1024, 1024},
		{512, 768, 512, 768},
	}
	for _, c := range cases {
		got := resourcesWith(&store.ServiceResources{MemoryBytes: c.mem, SwapMemoryBytes: c.swap}, advisorSettings{MemoryBytes: c.to})
		if got.SwapMemoryBytes != c.want {
			t.Errorf("%+v: swap = %d", c, got.SwapMemoryBytes)
		}
	}
}

func TestAppResources_RejectsNegativeAndOversizeShm(t *testing.T) {
	t.Setenv("APP_COMPOSE_MAX_SHM_BYTES", "")
	rt, db, cookie, proj := quotaFixture(t)
	cases := map[string]string{
		"negative memory": `,"resources":{"memory_bytes":-1073741824}`,
		"negative cpu":    `,"resources":{"nano_cpus":-1}`,
		"negative swap":   `,"resources":{"swap_memory_bytes":-1}`,
		"negative shm":    `,"resources":{"shm_size_bytes":-1}`,
		"huge shm":        `,"resources":{"shm_size_bytes":1000000000000000}`,
	}
	for name, extra := range cases {
		code, body := createQuotaApp(t, rt, cookie, "bad", proj, extra)
		var e codedError
		_ = json.Unmarshal([]byte(body), &e)
		if code != http.StatusBadRequest || e.Code != invalidResourcesCode {
			t.Errorf("%s: create = %d %s, want 400 %s", name, code, body, invalidResourcesCode)
		}
	}
	if code, body := createQuotaApp(t, rt, cookie, "ok", proj, `,"resources":{"shm_size_bytes":1073741824}`); code != http.StatusCreated {
		t.Fatalf("shm within the cap = %d %s, want 201", code, body)
	}
	put := `{"name":"ok","image":"levelrail/web:1","port":3000,"resources":{"shm_size_bytes":1000000000000000}}`
	if code, body := quotaDo(t, rt, cookie, http.MethodPut, "/api/v1/apps/ok", put); code != http.StatusBadRequest || !strings.Contains(body, invalidResourcesCode) {
		t.Fatalf("PUT huge shm = %d %s, want 400", code, body)
	}
	used, err := db.QuotaUsage(context.Background(), quota.ScopeProject, proj)
	if err != nil {
		t.Fatal(err)
	}
	if used.MemoryBytes < 0 || used.NanoCPUs < 0 {
		t.Fatalf("usage went negative: %+v", used)
	}
}
