package leftovers

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// Lima's download cache is shared by every Lima user on the Mac. An entry is ours only when it
// was not there before this install asked for it, which is what the record holds.
const imageRecord = "image-cache.json"

// imageCacheDir is where Lima keeps one download, named after its address.
func imageCacheDir(cacheRoot, address string) string {
	// ref: c36eb3521af7
	sum := sha256.Sum256([]byte(address))
	return filepath.Join(cacheRoot, "download", "by-url-sha256", hex.EncodeToString(sum[:]))
}

func claimed(dataDir string) ([]string, error) {
	raw, err := os.ReadFile(filepath.Join(dataDir, imageRecord)) //nolint:gosec // our data dir
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	err = json.Unmarshal(raw, &out)
	return out, err
}

// ClaimImages records the image addresses in a Lima template that are not cached yet. It must run
// before limactl downloads them.
func ClaimImages(dataDir, cacheRoot string, template []byte) error {
	var t struct {
		Images []struct {
			Location string `yaml:"location"`
		} `yaml:"images"`
	}
	if err := yaml.Unmarshal(template, &t); err != nil {
		return err
	}
	have, err := claimed(dataDir)
	if err != nil {
		return err
	}
	n := len(have)
	for _, img := range t.Images {
		// A local image file is not downloaded.
		if !strings.HasPrefix(img.Location, "http://") && !strings.HasPrefix(img.Location, "https://") {
			continue
		}
		if _, err := os.Lstat(imageCacheDir(cacheRoot, img.Location)); !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if !slices.Contains(have, img.Location) {
			have = append(have, img.Location)
		}
	}
	if len(have) == n {
		return nil
	}
	return saveClaims(dataDir, have)
}

// ImageRecordPath is the record of claimed downloads.
func ImageRecordPath(dataDir string) string { return filepath.Join(dataDir, imageRecord) }

// ReleaseMissing forgets addresses that are not cached: whoever downloads them next is not us.
// Never call it while a download of ours may still be starting.
func ReleaseMissing(dataDir, cacheRoot string) error {
	have, err := claimed(dataDir)
	if err != nil {
		return err
	}
	n := len(have)
	have = slices.DeleteFunc(have, func(a string) bool {
		_, err := os.Lstat(imageCacheDir(cacheRoot, a))
		return errors.Is(err, fs.ErrNotExist)
	})
	if len(have) == n {
		return nil
	}
	return saveClaims(dataDir, have)
}

func saveClaims(dataDir string, have []string) error {
	raw, err := json.Marshal(have)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dataDir, imageRecord), raw, 0o600)
}

// Images lists this install's own cached downloads. Links are never followed, so a path with a
// link in it below the cache root is left alone.
func Images(dataDir, cacheRoot string) []Item {
	addresses, err := claimed(dataDir)
	if err != nil {
		return nil
	}
	var paths []string
	for _, a := range addresses {
		dir := imageCacheDir(cacheRoot, a)
		resolved, err := filepath.EvalSymlinks(dir)
		if err != nil {
			continue
		}
		root, err := filepath.EvalSymlinks(cacheRoot)
		if err != nil || resolved != imageCacheDir(root, a) {
			continue
		}
		// Lima writes the address beside the data; a different one means the folder is not what we think.
		if u, err := os.ReadFile(filepath.Join(dir, "url")); err == nil && strings.TrimSpace(string(u)) != a { //nolint:gosec // hashed name under the cache
			continue
		}
		paths = append(paths, dir)
	}
	return Items(paths)
}
