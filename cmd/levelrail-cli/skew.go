package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/cliupdate"
	"github.com/glincker/levelrail/internal/selfupgrade"
)

type skewVerdict int

const (
	skewNone skewVerdict = iota
	skewNotice
	skewWarn
	skewNewer
)

// skewMinorWindow is how many minors the CLI may trail the server before warn;
// ADR 092 warns from one minor behind, so the window is zero.
const skewMinorWindow = 0

// releaseVersion is the only shape offered as an install target; the server's string is untrusted.
var releaseVersion = regexp.MustCompile(`^v?[0-9]{1,5}\.[0-9]{1,5}\.[0-9]{1,5}(-(alpha|beta|rc)\.[0-9]{1,5})?$`)

// skewRunUpdate is a test seam for the update call.
var skewRunUpdate = runUpdate

type semver struct{ major, minor, patch int }

// parseSkewVersion reads v1.5.16, 1.5.16-rc.1 and git describe strings; dev and unknown builds fail.
func parseSkewVersion(v string) (semver, bool) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return semver{}, false
	}
	n := make([]int, 3)
	for i, p := range parts {
		x, err := strconv.Atoi(p)
		if err != nil || x < 0 {
			return semver{}, false
		}
		n[i] = x
	}
	return semver{n[0], n[1], n[2]}, true
}

// evaluateSkew is pure: it never reads env, files or the network.
func evaluateSkew(cli, server string, window int) skewVerdict {
	c, ok1 := parseSkewVersion(cli)
	s, ok2 := parseSkewVersion(server)
	if !ok1 || !ok2 {
		return skewNone
	}
	switch {
	case c.major > s.major:
		return skewNewer
	case c.major < s.major:
		return skewWarn
	case c.minor > s.minor:
		return skewNewer
	case c.minor < s.minor:
		if s.minor-c.minor > window {
			return skewWarn
		}
		return skewNotice
	case c.patch < s.patch:
		return skewNotice
	}
	return skewNone
}

// skewSilent covers CI, pipes, JSON and the opt-outs the update nudge already honors.
func skewSilent(args []string, stderrTTY bool, lookupEnv func(string) (string, bool)) bool {
	if !stderrTTY || forceCI || ciEnv(lookupEnv) || hasNonInteractiveFlag(args) || wantsJSONOutput(args) || errorsAsJSON {
		return true
	}
	if v, ok := lookupEnv(envNoUpdateCheck); ok && truthy(v) {
		return true
	}
	return updateNoticesOff(lookupEnv)
}

// skewServerURL resolves the URL the way dispatch does (env aliases, current context), so it matches the key a command recorded.
func skewServerURL(prog string, lookupEnv func(string) (string, bool)) string {
	lookupEnv = localProfileLookup(prog, nil, currentContextLookup(prog, envAliasLookup(lookupEnv)))
	return strings.TrimRight(resolveAPIURL("", lookupEnv, prog, resolveProfile("", lookupEnv)), "/")
}

// recordServerVersion stores a version a command already fetched; it never makes a request.
func recordServerVersion(prog, serverURL, ver string) {
	if ver = apiclient.CleanServerVersion(ver); ver == "" {
		return
	}
	serverURL = strings.TrimRight(serverURL, "/")
	if dir, err := configDir(prog); err == nil {
		cliupdate.RecordServerVersion(dir, serverURL, ver)
	}
}

func skewMessage(prog, cli, server string, v skewVerdict, lookupEnv func(string) (string, bool)) (head, why string, next []string) {
	exe, _ := updateExePath()
	update := cliupdate.UpgradeCommand(cliupdate.DetectMethod(exe, lookupEnv), prog)
	switch v {
	case skewWarn:
		return fmt.Sprintf("this %s is %s, the server is %s", prog, cli, server),
			"some commands may be missing or behave differently", []string{update}
	case skewNotice:
		return fmt.Sprintf("this %s is %s, the server is %s", prog, cli, server),
			"the server has a newer release than this CLI", []string{update}
	}
	if v == skewNewer && isLocalVMURL(skewServerURL(prog, lookupEnv)) {
		next = []string{vmCommand(prog, "upgrade", lookupEnv)}
	}
	return fmt.Sprintf("this %s is %s, the server is %s", prog, cli, server),
		"this server may not have every command this CLI offers", next
}

// maybeSkewWarn prints at most one warning per run, from versions cached by earlier calls.
func maybeSkewWarn(prog string, args []string, stderr io.Writer, stderrTTY bool, lookupEnv func(string) (string, bool), now func() time.Time) {
	if len(args) == 0 || hintSkipVerbs[args[0]] || skewSilent(args, stderrTTY, lookupEnv) {
		return
	}
	dir, err := configDir(prog)
	if err != nil {
		return
	}
	url := skewServerURL(prog, lookupEnv)
	server := cliupdate.ServerVersionFor(dir, url)
	cli := localVersionInfo().Version
	v := evaluateSkew(cli, server, skewMinorWindow)
	// A newer CLI only matters on a failing command, never as an unprompted line.
	if v == skewNone || v == skewNewer {
		return
	}
	key := url + "|" + cli + "|" + server
	if !cliupdate.SkewDue(dir, key, updateNoticeEvery(lookupEnv), now) {
		return
	}
	head, why, next := skewMessage(prog, cli, server, v, lookupEnv)
	st := errorStyler(stderr, false)
	_, _ = io.WriteString(stderr, st.Warn("warn:")+"  "+head+"\n"+errorTailLines(st, why, next))
	offerSkewUpdate(prog, args, cli, server, stderr, lookupEnv)
}

// skewOfferTag returns the release tag to offer, only when it is a strictly newer release
// than this CLI and this CLI is itself a release build, so it can never downgrade.
// A prerelease is offered only to a prerelease CLI or on the beta channel.
func skewOfferTag(cli, server, channel string) (string, bool) {
	if !releaseVersion.MatchString(cli) || !releaseVersion.MatchString(server) {
		return "", false
	}
	if strings.Contains(server, "-") && !strings.Contains(cli, "-") && channel != cliupdate.ChannelBeta {
		return "", false
	}
	tag := "v" + strings.TrimPrefix(server, "v")
	if !selfupgrade.ValidTag(tag) || !cliupdate.Newer(cli, tag) {
		return "", false
	}
	return tag, true
}

// offerSkewUpdate asks once, under the warning's own rate limit, and only for a self-managed
// binary; the update call keeps its checksum and signature checks. Scripted runs are never asked.
func offerSkewUpdate(prog string, args []string, cli, server string, stderr io.Writer, lookupEnv func(string) (string, bool)) {
	channel, _ := lookupEnv(envChannel)
	tag, ok := skewOfferTag(cli, server, channel)
	if !ok || !autoUpdateAllowed(prog, args, lookupEnv) {
		return
	}
	exe, err := updateExePath()
	if err != nil || cliupdate.DetectMethod(exe, lookupEnv) != cliupdate.MethodBinary || cliupdate.ManagedPathHint(exe) != "" {
		return
	}
	_, _ = fmt.Fprintf(stderr, "update to %s? [y/N] ", tag)
	line, _ := bufio.NewReader(stdinSource).ReadString('\n')
	if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
		return
	}
	// The command already succeeded; a failed update reports itself and leaves the exit code alone.
	skewRunUpdate(prog, []string{"--version", tag, "--yes"}, stderr, stderr, lookupEnv)
}

// skewExplanation backs the failing-command paths (unknown command, HTTP 404); it ignores rate limits and silence.
func skewExplanation(prog string, lookupEnv func(string) (string, bool)) (why string, next []string, ok bool) {
	dir, err := configDir(prog)
	if err != nil {
		return "", nil, false
	}
	server := cliupdate.ServerVersionFor(dir, skewServerURL(prog, lookupEnv))
	cli := localVersionInfo().Version
	switch evaluateSkew(cli, server, skewMinorWindow) {
	case skewWarn, skewNotice:
		_, _, next := skewMessage(prog, cli, server, skewWarn, lookupEnv)
		return fmt.Sprintf("the server (%s) is newer than this CLI (%s), the command may not exist here", server, cli), next, true
	case skewNewer:
		_, _, next := skewMessage(prog, cli, server, skewNewer, lookupEnv)
		return fmt.Sprintf("this CLI (%s) is newer than the server (%s), the server may not have it", cli, server), next, true
	}
	return "", nil, false
}

// learnServerVersion fills the cache from the version header of an authenticated response,
// so the skew check works before the user ever ran status. Best effort, no request, no output.
func learnServerVersion(serverURL, ver string) {
	lookup := rawLookupEnv
	if lookup == nil {
		lookup = os.LookupEnv
	}
	if v, ok := lookup(envNoUpdateCheck); ok && truthy(v) {
		return
	}
	recordServerVersion(cliProg, serverURL, ver)
}

// cachedServerVersion is the server version an earlier command recorded for the current URL, or empty.
func cachedServerVersion(prog string, lookupEnv func(string) (string, bool)) string {
	dir, err := configDir(prog)
	if err != nil {
		return ""
	}
	return cliupdate.ServerVersionFor(dir, skewServerURL(prog, lookupEnv))
}
