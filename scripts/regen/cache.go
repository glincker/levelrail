package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"
)

type cacheRecord struct {
	Key     string `json:"key"`
	Outputs string `json:"outputs"`
}

// cacheDir lives under the OS user cache dir (or REGEN_CACHE_DIR), never in the repo.
func cacheDir() (string, error) {
	d := os.Getenv("REGEN_CACHE_DIR")
	if d == "" {
		base, err := os.UserCacheDir()
		if err != nil {
			return "", err
		}
		d = filepath.Join(base, "levelrail-regen")
	}
	return d, os.MkdirAll(d, 0o700) //nolint:gosec // developer tool cache dir
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path) //nolint:gosec // developer tool path
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// hashFiles digests paths and contents in sorted order so the key is deterministic.
func hashFiles(root string, files []string) (string, error) {
	sorted := append([]string(nil), files...)
	sort.Strings(sorted)
	h := sha256.New()
	for _, f := range sorted {
		sum, err := hashFile(filepath.Join(root, f))
		if err != nil {
			if os.IsNotExist(err) {
				sum = "missing"
			} else {
				return "", err
			}
		}
		h.Write([]byte(f + "\x00" + sum + "\n"))
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func cacheKey(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func readCache(id string) (cacheRecord, bool) {
	dir, err := cacheDir()
	if err != nil {
		return cacheRecord{}, false
	}
	raw, err := os.ReadFile(filepath.Join(dir, id+".json")) //nolint:gosec // cache path
	if err != nil {
		return cacheRecord{}, false
	}
	var rec cacheRecord
	return rec, json.Unmarshal(raw, &rec) == nil
}

func writeCache(id string, rec cacheRecord, maxBytes int64) {
	dir, err := cacheDir()
	if err != nil {
		return
	}
	raw, _ := json.Marshal(rec)
	tmp := filepath.Join(dir, id+".json.tmp")
	if os.WriteFile(tmp, raw, 0o600) == nil {
		_ = os.Rename(tmp, filepath.Join(dir, id+".json"))
	}
	trimCache(dir, maxBytes)
}

// trimCache deletes the oldest records until the directory fits under maxBytes; 0 or less keeps everything.
func trimCache(dir string, maxBytes int64) {
	if maxBytes <= 0 {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type item struct {
		path string
		size int64
		mod  time.Time
	}
	var items []item
	var total int64
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || e.IsDir() {
			continue
		}
		items = append(items, item{filepath.Join(dir, e.Name()), info.Size(), info.ModTime()})
		total += info.Size()
	}
	sort.Slice(items, func(i, j int) bool { return items[i].mod.Before(items[j].mod) })
	for _, it := range items {
		if total <= maxBytes {
			return
		}
		if os.Remove(it.path) == nil {
			total -= it.size
		}
	}
}
