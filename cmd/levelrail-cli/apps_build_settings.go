// spec: f07e404e25e4

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func appsBuildSettingsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps build-settings show <name>
  %[1]s apps build-settings set <name> [--builder TYPE] [--dockerfile PATH] [--target STAGE] [--no-cache=true|false] [--provider NAME]
      [--dockerfile-file FILE] [--patch-file FILE]... [--clear-patches] [--platforms LIST]

Settings persist and apply to every later build of the app; saving them
does not start a deploy. Builder and Dockerfile path need a git source.
--target picks a multi-stage Dockerfile stage, --no-cache skips the layer
cache on Dockerfile builds, --provider pins the Railpack provider (a build
that detects another one fails). Pass an empty value to clear a field.
--dockerfile-file replaces the repository Dockerfile at build time (an empty
path removes the override). Each --patch-file is a unified diff applied in
the order given to the checkout before the build; the list replaces the
stored one, and --clear-patches empties it.
--platforms amd64,arm64 builds one image that runs on Intel, AMD and ARM
servers. It needs the built-in registry; an empty value goes back to building
for the app's own server.
%[2]s`, prog, commonFlagsHelp)
}

func runAppsBuildSettings(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsBuildSettingsUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsBuildSettingsUsage(prog))
		return exitOK
	case "show":
		return runBuildSettingsShow(prog, args[1:], stdout, stderr, lookupEnv)
	case "set":
		return runBuildSettingsSet(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps build-settings subcommand %q\n\n%s", prog, args[0], appsBuildSettingsUsage(prog))
		return exitUsage
	}
}

func runBuildSettingsShow(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseCLICall(prog, "apps build-settings show", appsBuildSettingsUsage(prog), args, stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	if len(c.fs.Args()) != 1 {
		return c.invalid("expected exactly one app name")
	}
	s, err := c.client.GetAppBuildSettings(context.Background(), c.fs.Arg(0))
	if err != nil {
		return c.fail(fmt.Errorf("get build settings: %w", err))
	}
	return c.render(s, func() { printBuildSettings(stdout, s) })
}

func runBuildSettingsSet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var (
		builder, dockerfile, target, provider string
		noCache                               bool
		dockerfileFile                        string
		patchFiles                            []string
		clearPatches                          bool
		platforms                             string
	)
	c, code, ok := parseCLICall(prog, "apps build-settings set", appsBuildSettingsUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&builder, "builder", "", "build type: dockerfile, railpack or static")
		fs.StringVar(&dockerfile, "dockerfile", "", "Dockerfile path relative to the repository root")
		fs.StringVar(&target, "target", "", "multi-stage Dockerfile target stage")
		fs.BoolVar(&noCache, "no-cache", false, "skip the BuildKit layer cache on Dockerfile builds")
		fs.StringVar(&provider, "provider", "", "Railpack provider the build must detect")
		fs.StringVar(&dockerfileFile, "dockerfile-file", "", "file whose text replaces the repository Dockerfile at build time")
		fs.Func("patch-file", "unified diff file applied to the checkout before the build (repeatable)", func(v string) error {
			patchFiles = append(patchFiles, v)
			return nil
		})
		fs.BoolVar(&clearPatches, "clear-patches", false, "remove every stored source patch")
		fs.StringVar(&platforms, "platforms", "", "CPU types one image is built for, for example amd64,arm64")
	})
	if !ok {
		return code
	}
	if len(c.fs.Args()) != 1 {
		return c.invalid("expected exactly one app name")
	}
	var req apiclient.SetAppBuildSettingsRequest
	c.fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "builder":
			req.Builder = &builder
		case "dockerfile":
			req.DockerfilePath = &dockerfile
		case "target":
			req.Target = &target
		case "no-cache":
			req.NoCache = &noCache
		case "provider":
			req.Provider = &provider
		case "platforms":
			list := parsePlatforms(platforms)
			req.Platforms = &list
		}
	})
	if err := fillBuildSourceChanges(&req, dockerfileFile, flagSet(c.fs, "dockerfile-file"), patchFiles, clearPatches); err != nil {
		return c.invalid("%v", err)
	}
	if req == (apiclient.SetAppBuildSettingsRequest{}) {
		return c.invalid("set at least one of --builder, --dockerfile, --target, --no-cache, --provider, --dockerfile-file, --patch-file, --clear-patches, --platforms")
	}
	s, err := c.client.SetAppBuildSettings(context.Background(), c.fs.Arg(0), req)
	if err != nil {
		return c.fail(fmt.Errorf("set build settings: %w", err))
	}
	return c.render(s, func() {
		_, _ = fmt.Fprintln(stdout, "build settings saved; the next build uses them")
		printBuildSettings(stdout, s)
	})
}

func printBuildSettings(w io.Writer, s apiclient.AppBuildSettings) {
	show := func(v string) string {
		if v == "" {
			return "(default)"
		}
		return v
	}
	_, _ = fmt.Fprintf(w, "builder:     %s\ndockerfile:  %s\ntarget:      %s\nno cache:    %t\nprovider:    %s\n",
		show(s.Builder), show(s.DockerfilePath), show(s.Target), s.NoCache, show(s.Provider))
	override := "(none)"
	if s.DockerfileOverride != "" {
		override = "in use, sha256 " + sha256Hex(s.DockerfileOverride)
	}
	_, _ = fmt.Fprintf(w, "override:    %s\nplatforms:   %s\npatches:     %d\n", override, platformsText(s), len(s.Patches))
	for _, p := range s.Patches {
		_, _ = fmt.Fprintf(w, "  %s  sha256 %s\n", p.Name, sha256Hex(p.Diff))
	}
}

// parsePlatforms accepts "arm64" as short for "linux/arm64"; the server checks the names.
func parsePlatforms(v string) []string {
	out := []string{}
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		if !strings.Contains(p, "/") {
			p = "linux/" + p
		}
		out = append(out, p)
	}
	return out
}

func platformsText(s apiclient.AppBuildSettings) string {
	text := "the app's server"
	if len(s.Platforms) > 0 {
		text = strings.Join(s.Platforms, ", ")
	}
	switch s.PlatformsBlocked {
	case "":
		return text
	case "registry_off":
		return text + " (one image for several CPU types needs the built-in registry, which is off)"
	case "registry_key":
		return text + " (one image for several CPU types needs a registry signing key: set APP_REGISTRY_TOKEN_KEY_FILE on the control plane)"
	case "transfer_off":
		return text + " (one image for several CPU types needs build.transfer_mode set to registry)"
	}
	return text + " (one image for several CPU types has to wait: the registry does not accept build pushes yet)"
}

func flagSet(fs *flag.FlagSet, name string) bool {
	found := false
	fs.Visit(func(f *flag.Flag) { found = found || f.Name == name })
	return found
}

// fillBuildSourceChanges reads the override and patch files; texts go to the API, never to output.
func fillBuildSourceChanges(req *apiclient.SetAppBuildSettingsRequest, dockerfileFile string, dockerfileSet bool, patchFiles []string, clearPatches bool) error {
	if dockerfileSet {
		text := ""
		if dockerfileFile != "" {
			b, err := os.ReadFile(dockerfileFile) //nolint:gosec // operator-chosen path
			if err != nil {
				return fmt.Errorf("read --dockerfile-file: %w", err)
			}
			text = string(b)
		}
		req.DockerfileOverride = &text
	}
	if clearPatches && len(patchFiles) > 0 {
		return errors.New("--clear-patches cannot be combined with --patch-file")
	}
	if clearPatches || len(patchFiles) > 0 {
		list := []apiclient.BuildPatch{}
		for _, f := range patchFiles {
			b, err := os.ReadFile(f) //nolint:gosec // operator-chosen path
			if err != nil {
				return fmt.Errorf("read --patch-file: %w", err)
			}
			list = append(list, apiclient.BuildPatch{Name: filepath.Base(f), Diff: string(b)})
		}
		req.Patches = &list
	}
	return nil
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
