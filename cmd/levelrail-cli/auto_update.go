package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/cliupdate"
)

const settingAutoUpdate = "auto-update"

// autoUpdateTerminal is a test seam: prompts and swaps need a person at all three streams.
var autoUpdateTerminal = func() bool {
	return isTerminal(os.Stdin) && isTerminal(os.Stdout) && isTerminal(os.Stderr)
}

var autoUpdateSkipVerbs = map[string]bool{"config": true, "mcp": true, "__complete": true}

// machineOutputArgs reports any explicit output shaping, which marks a scripted call.
func machineOutputArgs(args []string) bool {
	// ref: cdcffbe840da
	for _, a := range args {
		if a == "--" {
			return false
		}
		name, _, _ := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if strings.HasPrefix(a, "-") && (name == "json" || name == "output" || name == "o" || name == "query") {
			return true
		}
	}
	return false
}

// autoUpdateAllowed rejects every run that is not an ordinary interactive command.
func autoUpdateAllowed(prog string, args []string, lookupEnv func(string) (string, bool)) bool {
	if len(args) == 0 || hintSkipVerbs[args[0]] || autoUpdateSkipVerbs[args[0]] || machineOutputArgs(args) {
		return false
	}
	for _, a := range args {
		if a == "update" || a == "self-update" {
			return false
		}
	}
	if out := readSetting(prog, settingOutput); out != "" && out != "table" {
		return false
	}
	if forceCI || ciEnv(lookupEnv) || hasNonInteractiveFlag(args) || !autoUpdateTerminal() {
		return false
	}
	if v, ok := lookupEnv(envNoUpdateCheck); ok && truthy(v) {
		return false
	}
	return true
}

// autoUpdateInstall returns the executable when this install may be updated automatically.
func autoUpdateInstall(lookupEnv func(string) (string, bool)) (string, bool) {
	exe, err := updateExePath()
	if err != nil {
		return "", false
	}
	method := cliupdate.DetectMethod(exe, lookupEnv)
	return exe, cliupdate.AutoEligible(method, exe, localVersionInfo().Version, runtime.GOOS)
}

// autoUpdateActive reports whether the opt-in covers this install, which makes the plain hint redundant.
func autoUpdateActive(prog string, lookupEnv func(string) (string, bool)) bool {
	mode := readSetting(prog, settingAutoUpdate)
	if mode != cliupdate.AutoAsk && mode != cliupdate.AutoOn {
		return false
	}
	_, ok := autoUpdateInstall(lookupEnv)
	return ok
}

func readAnswer() string {
	line, _ := bufio.NewReader(stdinSource).ReadString('\n')
	return strings.ToLower(strings.TrimSpace(line))
}

// offerAutoUpdate asks once, and only when an already cached check shows a newer release.
func offerAutoUpdate(prog, dir string, stderr io.Writer) string {
	current := localVersionInfo().Version
	latest, _, ok := cliupdate.Hinter{Dir: dir}.Cached()
	if !ok || !cliupdate.Newer(current, latest) {
		return ""
	}
	_, _ = fmt.Fprintf(stderr, "%s is available (you have %s). Keep this CLI up to date automatically?\nType on, ask, or press Enter for off: ", latest, current)
	mode := readAnswer()
	if mode != cliupdate.AutoOn && mode != cliupdate.AutoAsk {
		mode = cliupdate.AutoOff
	}
	if err := writeSetting(prog, settingAutoUpdate, mode); err != nil {
		return ""
	}
	_, _ = fmt.Fprintf(stderr, "Saved. Change it with: %s config set %s off|ask|on\n", prog, settingAutoUpdate)
	return mode
}

// maybeAutoUpdate runs after a successful command and never changes its exit code.
func maybeAutoUpdate(prog string, args []string, stderr io.Writer, lookupEnv func(string) (string, bool)) {
	mode := readSetting(prog, settingAutoUpdate)
	if mode != "" && mode != cliupdate.AutoAsk && mode != cliupdate.AutoOn {
		return
	}
	if !autoUpdateAllowed(prog, args, lookupEnv) {
		return
	}
	exe, ok := autoUpdateInstall(lookupEnv)
	if !ok {
		return
	}
	dir, err := configDir(prog)
	if err != nil {
		return
	}
	if mode == "" {
		mode = offerAutoUpdate(prog, dir, stderr)
	}
	if mode != cliupdate.AutoAsk && mode != cliupdate.AutoOn {
		return
	}
	src, err := updateSource(lookupEnv)
	if err != nil {
		return
	}
	auto := cliupdate.Auto{
		Source: src, Current: localVersionInfo().Version, ExePath: exe, Dir: dir,
		Interval:    time.Duration(updateIntervalDays(lookupEnv)) * 24 * time.Hour,
		TUFCacheDir: filepath.Join(dir, tufCacheDirName), Verify: updateVerify,
	}
	wait := defaultUpdateHintWaitMS
	if v, ok := lookupEnv(envUpdateHintWaitMS); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
			wait = n
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(wait)*time.Millisecond)
	defer cancel()
	target := auto.Plan(ctx)
	if target == "" {
		return
	}
	if mode == cliupdate.AutoAsk {
		_, _ = fmt.Fprintf(stderr, "Update %s from %s to %s now? [y/N] ", prog, auto.Current, target)
		if a := readAnswer(); a != "y" && a != "yes" {
			return
		}
	} else {
		_, _ = fmt.Fprintf(stderr, "Updating %s from %s to %s...\n", prog, auto.Current, target)
	}
	res, err := auto.Apply(context.Background(), target)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: automatic update skipped: %s\n", prog, err)
		return
	}
	if res.Action == cliupdate.ActionUpdated {
		_, _ = fmt.Fprintf(stderr, "Updated to %s. Undo with: %s update --rollback\n", res.Target, prog)
	}
}
