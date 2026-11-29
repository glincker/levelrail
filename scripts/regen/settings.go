package main

import (
	"os"
	"runtime"
	"strconv"
)

// Settings are read once from the environment; every default lives here.
type Settings struct {
	Jobs          int
	BudgetSeconds int
	CacheOn       bool
	CacheMaxMB    int
	Base          string
}

func loadSettings() Settings {
	jobs := envInt("REGEN_JOBS", 0)
	if jobs <= 0 {
		jobs = max(1, runtime.NumCPU()/2)
	}
	return Settings{
		Jobs:          jobs,
		BudgetSeconds: envInt("REGEN_BUDGET_SECONDS", 0),
		CacheOn:       os.Getenv("REGEN_CACHE") != "off",
		CacheMaxMB:    envInt("REGEN_CACHE_MAX_MB", 16),
		Base:          envStr("REGEN_BASE", "origin/release/v1.5.16"),
	}
}

func envInt(key string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(key)); err == nil {
		return v
	}
	return def
}

func envStr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func (s Settings) cacheMaxBytes() int64 { return int64(s.CacheMaxMB) << 20 }
