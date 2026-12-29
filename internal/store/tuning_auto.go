package store

import "strconv"

// Env vars for the sizes used while the cache and mmap settings are 0; a percent of 0 keeps SQLite's default.
const (
	EnvDBCacheAutoPercent = "APP_DB_CACHE_AUTO_PERCENT"
	EnvDBMmapAutoPercent  = "APP_DB_MMAP_AUTO_PERCENT"
)

const (
	defaultCacheAutoPercent = 2
	defaultMmapAutoPercent  = 6
	maxAutoPercent          = 25
	// Smaller hosts keep SQLite's defaults.
	minAutoTuneMemory = int64(1000) << 20
	// The cache is per connection, so both ends are bounded.
	minAutoCacheMB = 2
	maxAutoCacheMB = 64
	maxAutoMmapMB  = 256
)

func autoPercent(getenv func(string) string, key string, def int) int {
	// ref: 7095bfdc8669
	n, err := strconv.Atoi(getenv(key))
	if err != nil || n < 0 || n > maxAutoPercent {
		return def
	}
	return n
}

// withHostDefaults fills a zero cache or mmap size from total bytes of memory shared by conns connections.
func (t Tuning) withHostDefaults(total int64, conns int, getenv func(string) string) Tuning {
	if total < minAutoTuneMemory || conns < 1 {
		return t
	}
	totalMB := int(total >> 20)
	if pct := autoPercent(getenv, EnvDBCacheAutoPercent, defaultCacheAutoPercent); t.CacheSizeMB == 0 && pct > 0 {
		t.CacheSizeMB = min(max(totalMB*pct/100/conns, minAutoCacheMB), maxAutoCacheMB)
	}
	if pct := autoPercent(getenv, EnvDBMmapAutoPercent, defaultMmapAutoPercent); t.MmapSizeMB == 0 && pct > 0 {
		t.MmapSizeMB = min(totalMB*pct/100, maxAutoMmapMB)
	}
	return t
}

// connCount is the writer plus the read pool.
func (db *DB) connCount() int {
	if db.ro == nil {
		return 1
	}
	return 1 + db.ro.Stats().MaxOpenConnections
}
