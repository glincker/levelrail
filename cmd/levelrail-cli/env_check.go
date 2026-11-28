package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/compose"
)

const envCheckFormats = "text, json or github"

func envCheckUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s env check <app> [--file .env.example]... [--schema env.schema.json]... [--compose docker-compose.yml]... [--format text|json|github] [flags]

Checks that the app has every env key the repo files declare, plus the app's own
env contract. Only key names go to the server, never values. Exit 0 when clean,
1 when a key is missing or broken, 2 when a file cannot be read.

--file reads KEY=value lines (.env.example style). --schema reads a JSON schema
whose "properties" are the keys; "required" narrows which ones must exist.
--compose reads keys written as ${VAR:?message}. With --format github each
problem prints as a workflow error annotation naming the file.
`, prog)
}

type envCheckSource struct {
	file string
	keys []apiclient.EnvWantedKey
}

func runEnvCheck(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "env check", "print the result as JSON to stdout and nothing else", stderr)
	var files, schemas, composes stringListFlag
	fs.Var(&files, "file", "a .env.example style file listing the keys the code reads; repeatable")
	fs.Var(&schemas, "schema", "a JSON schema file whose properties are env keys; repeatable")
	fs.Var(&composes, "compose", "a compose file; keys written as ${VAR:?msg} are required; repeatable")
	format := fs.String("format", "text", "output format: "+envCheckFormats)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, envCheckUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, _, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() != 1 {
		_, _ = fmt.Fprintf(stderr, "%s: env check takes exactly one app name\n", prog)
		return exitValidation
	}
	if jsonOut {
		*format = "json"
	}
	switch *format {
	case "text", "json", "github":
	default:
		_, _ = fmt.Fprintf(stderr, "%s: --format must be %s\n", prog, envCheckFormats)
		return exitValidation
	}
	sources, err := loadEnvCheckSources(files, schemas, composes)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %v\n", prog, err)
		return exitValidation
	}
	wanted, owners := mergeEnvCheckSources(sources)
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.CheckEnvContractKeys(context.Background(), fs.Arg(0), wanted)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	switch *format {
	case "github":
		printEnvCheckGitHub(stdout, res, owners)
	case "json":
		if err := writeJSONValue(stdout, res); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitCodeForError(err)
		}
	default:
		printEnvContractViolations(stdout, res)
	}
	if len(res.Violations) > 0 {
		return exitCheckFailed
	}
	return exitOK
}

func loadEnvCheckSources(files, schemas, composes []string) ([]envCheckSource, error) {
	var out []envCheckSource
	for _, f := range files {
		raw, err := os.ReadFile(f) //nolint:gosec // the caller names the file on purpose
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", f, err)
		}
		src := envCheckSource{file: f}
		for _, e := range parseEnvFileBytes(raw) {
			src.keys = append(src.keys, apiclient.EnvWantedKey{Key: e.Key})
		}
		out = append(out, src)
	}
	for _, f := range schemas {
		raw, err := os.ReadFile(f) //nolint:gosec // the caller names the file on purpose
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", f, err)
		}
		keys, err := parseEnvSchemaKeys(raw)
		if err != nil {
			return nil, fmt.Errorf("%s is not a usable env schema: %w", f, err)
		}
		out = append(out, envCheckSource{file: f, keys: keys})
	}
	for _, f := range composes {
		raw, err := os.ReadFile(f) //nolint:gosec // the caller names the file on purpose
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", f, err)
		}
		parsed, err := compose.Parse(raw)
		if err != nil {
			return nil, fmt.Errorf("%s is not a usable compose file: %w", f, err)
		}
		src := envCheckSource{file: f}
		for _, names := range compose.RequiredEnvKeys(parsed) {
			for _, k := range names {
				src.keys = append(src.keys, apiclient.EnvWantedKey{Key: k})
			}
		}
		out = append(out, src)
	}
	return out, nil
}

// parseEnvSchemaKeys reads property names as keys. Without a required list every property is required.
func parseEnvSchemaKeys(raw []byte) ([]apiclient.EnvWantedKey, error) {
	var doc struct {
		Properties map[string]json.RawMessage `json:"properties"`
		Required   *[]string                  `json:"required"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	if len(doc.Properties) == 0 {
		return nil, fmt.Errorf("no properties")
	}
	req := map[string]bool{}
	if doc.Required != nil {
		for _, k := range *doc.Required {
			req[k] = true
		}
	}
	keys := make([]string, 0, len(doc.Properties))
	for k := range doc.Properties {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]apiclient.EnvWantedKey, 0, len(keys))
	for _, k := range keys {
		out = append(out, apiclient.EnvWantedKey{Key: k, Optional: doc.Required != nil && !req[k]})
	}
	return out, nil
}

// mergeEnvCheckSources dedupes keys across files (required wins) and remembers the first file naming each.
func mergeEnvCheckSources(sources []envCheckSource) ([]apiclient.EnvWantedKey, map[string]string) {
	idx := map[string]int{}
	owners := map[string]string{}
	var out []apiclient.EnvWantedKey
	for _, s := range sources {
		for _, k := range s.keys {
			i, seen := idx[k.Key]
			if !seen {
				idx[k.Key] = len(out)
				owners[k.Key] = s.file
				out = append(out, k)
				continue
			}
			if !k.Optional && out[i].Optional {
				out[i].Optional = false
				owners[k.Key] = s.file
			}
		}
	}
	return out, owners
}

// printEnvCheckGitHub writes workflow annotations. The file is the one that declared the key, else none.
func printEnvCheckGitHub(out io.Writer, res apiclient.EnvContractCheckResource, owners map[string]string) {
	for _, v := range res.Violations {
		msg := escapeGitHubAnnotation(fmt.Sprintf("%s %s: %s", v.Key, v.Kind, v.Reason))
		if f, ok := owners[v.Key]; ok {
			_, _ = fmt.Fprintf(out, "::error file=%s::%s\n", escapeGitHubProperty(f), msg)
			continue
		}
		_, _ = fmt.Fprintf(out, "::error::%s\n", msg)
	}
}

func escapeGitHubAnnotation(s string) string {
	return strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A").Replace(s)
}

func escapeGitHubProperty(s string) string {
	return strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A", ":", "%3A", ",", "%2C").Replace(s)
}
