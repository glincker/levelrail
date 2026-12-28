package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/catalog"
	"github.com/glincker/levelrail/internal/compose"
	"golang.org/x/crypto/bcrypt"
)

const bytesPerGB = 1 << 30

// ensureImages makes every image present, returning a skip reason for an
// image that is too large or absent with pulling off, and an error for a
// pull that failed.
func ensureImages(ctx context.Context, images []string, o options) (string, error) {
	limit := int64(o.maxImageGB * bytesPerGB)
	for _, img := range images {
		if size, ok := localImageSize(ctx, img); ok {
			if size > limit {
				return fmt.Sprintf("image %s is %.1f GB locally, over the %.1f GB limit", img, float64(size)/bytesPerGB, o.maxImageGB), nil
			}
			continue
		}
		if !o.pull {
			return "image " + img + " is not present locally (run with -pull)", nil
		}
		if size, ok := registryImageSize(ctx, img); ok && size > limit {
			return fmt.Sprintf("image %s is %.1f GB compressed, over the %.1f GB limit", img, float64(size)/bytesPerGB, o.maxImageGB), nil
		}
		if _, err := docker(ctx, "pull", "-q", img); err != nil {
			return "", fmt.Errorf("image pull failed for %s: %w", img, err)
		}
	}
	return "", nil
}

func localImageSize(ctx context.Context, img string) (int64, bool) {
	out, err := docker(ctx, "image", "inspect", "--format", "{{.Size}}", img)
	if err != nil {
		return 0, false
	}
	n, err := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
	return n, err == nil
}

type manifestEntry struct {
	Descriptor struct {
		Platform struct {
			Architecture string `json:"architecture"`
			OS           string `json:"os"`
		} `json:"platform"`
	} `json:"Descriptor"`
	OCIManifest struct {
		Layers []struct {
			Size int64 `json:"size"`
		} `json:"layers"`
	} `json:"OCIManifest"`
	SchemaV2Manifest struct {
		Layers []struct {
			Size int64 `json:"size"`
		} `json:"layers"`
	} `json:"SchemaV2Manifest"`
}

// registryImageSize sums the compressed layers of the image for this
// machine's platform; ok is false when the registry cannot say.
func registryImageSize(ctx context.Context, img string) (int64, bool) {
	out, err := docker(ctx, "manifest", "inspect", "-v", img)
	if err != nil {
		return 0, false
	}
	var entries []manifestEntry
	if strings.HasPrefix(strings.TrimSpace(out), "[") {
		if json.Unmarshal([]byte(out), &entries) != nil {
			return 0, false
		}
	} else {
		var one manifestEntry
		if json.Unmarshal([]byte(out), &one) != nil {
			return 0, false
		}
		entries = []manifestEntry{one}
	}
	for _, e := range entries {
		p := e.Descriptor.Platform
		if len(entries) > 1 && (p.OS != "linux" || p.Architecture != runtime.GOARCH) {
			continue
		}
		var sum int64
		for _, l := range append(e.OCIManifest.Layers, e.SchemaV2Manifest.Layers...) {
			sum += l.Size
		}
		return sum, sum > 0
	}
	return 0, false
}

var magicVar = regexp.MustCompile(`\$\{?(SERVICE_[A-Za-z0-9_]+?)(:-[^}]*)?(\}|\b)`)

// writeProject writes the template's compose file and a .env that fills
// every magic variable and installer prompt the way a deploy would.
func writeProject(dir string, t catalog.Template) error {
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte(t.Compose), 0o600); err != nil {
		return fmt.Errorf("write compose: %w", err)
	}
	env := map[string]string{}
	for _, m := range magicVar.FindAllStringSubmatch(t.Compose, -1) {
		if m[2] != "" {
			continue
		}
		env[m[1]] = magicValue(m[1])
	}
	if t.Manifest != nil {
		for _, p := range t.Manifest.Env {
			env[p.Key] = promptValue(p)
			// Catalog compose refers to unsupplied required prompts by this name.
			if p.Required && p.Default == "" && p.Generate == "" {
				env["SERVICE_PROMPT_"+p.Key] = env[p.Key]
			}
		}
	}
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		v := env[k]
		// Single quotes keep compose from interpolating the $ in a password hash.
		if strings.Contains(v, "$") {
			v = "'" + v + "'"
		}
		fmt.Fprintf(&b, "%s=%s\n", k, v)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(b.String()), 0o600); err != nil {
		return fmt.Errorf("write env: %w", err)
	}
	return nil
}

// magicValue generates exactly what a deploy would, length hint included.
func magicValue(name string) string {
	vars := compose.FindMagicVars("$" + name)
	if len(vars) != 1 {
		return randomHex(16)
	}
	switch v := vars[0]; v.Kind {
	case "FQDN":
		return "localhost"
	case "URL":
		return "http://localhost"
	case "USER":
		return "smoke" + randomHex(4)
	default:
		if out, err := compose.GenerateValue(v.Kind, v.Length); err == nil {
			return out
		}
		return randomHex(16)
	}
}

func promptValue(p catalog.EnvPrompt) string {
	switch {
	case p.Default != "":
		return p.Default
	case p.Generate != "":
		n := p.Length
		if n <= 0 {
			n = 32
		}
		return randomHex((n + 1) / 2)[:n]
	case strings.Contains(p.Description, "bcrypt-hash"):
		// These apps refuse to boot on anything but user:hash pairs.
		h, err := bcrypt.GenerateFromPassword([]byte("Smoke!Value-1234"), bcrypt.MinCost)
		if err != nil {
			return "smoke"
		}
		return "smoke:" + string(h)
	case p.Secret:
		// Some apps enforce password rules on first boot.
		return "Smoke!Value-1234"
	case strings.HasSuffix(p.Key, "_URL"):
		// Apps validate address inputs as URLs at boot.
		return "https://" + strings.ReplaceAll(strings.ToLower(strings.TrimSuffix(p.Key, "_URL")), "_", "-") + ".localhost"
	default:
		return "smoke"
	}
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
