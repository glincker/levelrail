package importplan

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// EnvRead is the first place a checkout reads a variable.
type EnvRead struct {
	Key  string
	File string
	Line int
}

// EnvScan is what a checkout says about its variables. Mentioned holds wanted names seen anywhere.
type EnvScan struct {
	Reads     []EnvRead
	Mentioned map[string]bool
	Files     int
	Truncated bool
}

// EnvScanLimits bounds the walk over an untrusted checkout.
type EnvScanLimits struct {
	MaxFiles int
	MaxBytes int64
}

const envScanFileLimit = 1 << 20

const envName = `([A-Z_][A-Z0-9_]*)`

func envPatterns(exprs ...string) []*regexp.Regexp {
	// ref: feb0ecb7b5c3
	out := make([]*regexp.Regexp, len(exprs))
	for i, e := range exprs {
		out[i] = regexp.MustCompile(e)
	}
	return out
}

var (
	nodeEnvReads = envPatterns(
		`(?:process\.env|import\.meta\.env|Bun\.env)\??\.`+envName+`\b`,
		`(?:process\.env|import\.meta\.env|Bun\.env)\[\s*['"`+"`"+`]`+envName+`['"`+"`"+`]`,
		`Deno\.env\.get\(\s*['"]`+envName+`['"]`,
		`\benv\(\s*['"]`+envName+`['"]`,
	)
	nodeDestructure = regexp.MustCompile(`\{([^{}]*)\}\s*=\s*process\.env\b`)
	envReadsByExt   = map[string][]*regexp.Regexp{
		".py": envPatterns(
			`environ(?:\.get|\.setdefault|\.pop)?\s*[\[(]\s*['"]`+envName+`['"]`,
			`\bgetenv\(\s*['"]`+envName+`['"]`,
		),
		".go":  envPatterns(`os\.(?:Getenv|LookupEnv)\(\s*"` + envName + `"`),
		".rb":  envPatterns(`ENV(?:\.fetch)?\s*[\[(]\s*['"]` + envName + `['"]`),
		".php": envPatterns(`(?:\bgetenv|\benv)\(\s*['"]`+envName+`['"]`, `\$_ENV\[\s*['"]`+envName+`['"]`),
	}
	envScanWord = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)
)

func init() {
	for _, ext := range []string{".js", ".jsx", ".ts", ".tsx", ".mjs", ".cjs", ".vue", ".svelte", ".astro", ".prisma"} {
		envReadsByExt[ext] = nodeEnvReads
	}
}

var envScanSkipDirs = map[string]bool{
	".git": true, "node_modules": true, "vendor": true, "dist": true, "build": true, "target": true,
	".next": true, ".nuxt": true, ".venv": true, "venv": true, "__pycache__": true, "coverage": true,
	"test": true, "tests": true, "__tests__": true, "spec": true, "testdata": true,
}

// envScanMention reports whether a file can name a variable without reading it in code, such as compose or config.
func envScanMention(name string) bool {
	if strings.HasPrefix(name, "Dockerfile") || name == "Procfile" {
		return true
	}
	switch filepath.Ext(name) {
	case ".yml", ".yaml", ".toml", ".sh", ".conf", ".ini", ".xml", ".properties", ".json", ".java", ".kt", ".rs", ".cs", ".ex", ".exs", ".erb":
		return !strings.HasSuffix(name, "lock.json")
	}
	return false
}

func envScanTestFile(name string) bool {
	return strings.HasSuffix(name, "_test.go") || strings.Contains(name, ".test.") || strings.Contains(name, ".spec.")
}

// ScanEnvReads walks dir and reports the variables its code reads. Links are never followed and no value is read.
func ScanEnvReads(dir string, wanted []string, limits EnvScanLimits) (EnvScan, error) {
	out := EnvScan{Mentioned: map[string]bool{}}
	want := make(map[string]bool, len(wanted))
	for _, w := range wanted {
		want[w] = true
	}
	seen := map[string]bool{}
	var total int64
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != dir && envScanSkipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		patterns := envReadsByExt[filepath.Ext(d.Name())]
		if !d.Type().IsRegular() || envScanTestFile(d.Name()) || (patterns == nil && !envScanMention(d.Name())) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Size() > envScanFileLimit {
			return nil
		}
		if out.Files >= limits.MaxFiles || total+info.Size() > limits.MaxBytes {
			out.Truncated = true
			return filepath.SkipAll
		}
		text, err := readEnvScanFile(path)
		if err != nil {
			return err
		}
		out.Files++
		total += info.Size()
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		for _, w := range envScanWord.FindAllString(text, -1) {
			if want[w] {
				out.Mentioned[w] = true
			}
		}
		scanEnvText(text, filepath.ToSlash(rel), patterns, seen, &out)
		return nil
	})
	slices.SortFunc(out.Reads, func(a, b EnvRead) int { return strings.Compare(a.Key, b.Key) })
	return out, err
}

func readEnvScanFile(path string) (string, error) {
	f, err := os.Open(path) //nolint:gosec // a regular file under a server-made checkout
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, envScanFileLimit))
	return string(b), err
}

func scanEnvText(text, file string, patterns []*regexp.Regexp, seen map[string]bool, out *EnvScan) {
	if patterns == nil {
		return
	}
	add := func(key string, at int) {
		if !seen[key] {
			seen[key] = true
			out.Reads = append(out.Reads, EnvRead{Key: key, File: file, Line: strings.Count(text[:at], "\n") + 1})
		}
	}
	for _, re := range patterns {
		for _, m := range re.FindAllStringSubmatchIndex(text, -1) {
			add(text[m[2]:m[3]], m[2])
		}
	}
	if !slices.Equal(patterns, nodeEnvReads) {
		return
	}
	for _, m := range nodeDestructure.FindAllStringSubmatchIndex(text, -1) {
		for _, part := range strings.Split(text[m[2]:m[3]], ",") {
			name, _, _ := strings.Cut(part, ":")
			name, _, _ = strings.Cut(name, "=")
			name = strings.TrimSpace(name)
			if name != "" && envScanWord.FindString(name) == name && name == strings.ToUpper(name) {
				add(name, m[2])
			}
		}
	}
}
