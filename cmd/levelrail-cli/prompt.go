package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/clistyle"
)

const (
	envPromptTTL     = "LEVELRAIL_PROMPT_TTL"
	envPromptTimeout = "LEVELRAIL_PROMPT_TIMEOUT"

	defaultPromptTTL     = 120 * time.Second
	defaultPromptTimeout = 3 * time.Second

	promptNameMax = 32
)

const (
	promptOK       = "ok"
	promptDegraded = "degraded"
	promptDown     = "down"
	promptUnknown  = "unknown"
)

// promptCache is the only thing the prompt reads: no URL and no token, so it is safe to print from.
type promptCache struct {
	Profile   string    `json:"profile"`
	Status    string    `json:"status"`
	CheckedAt time.Time `json:"checked_at"`
}

type promptJSON struct {
	Profile   string `json:"profile"`
	Status    string `json:"status"`
	CheckedAt string `json:"checked_at"`
	Stale     bool   `json:"stale"`
}

// cleanPromptName keeps printable ASCII only and caps the length, so a profile name never injects escapes into a prompt.
func cleanPromptName(s string) string {
	var b strings.Builder
	for i := 0; i < len(s) && b.Len() < promptNameMax; i++ {
		if s[i] >= 0x21 && s[i] <= 0x7e {
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func promptCachePath(dir, profile string) string {
	b := []byte(cleanPromptName(profile))
	for i, c := range b {
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '-' && c != '_' {
			b[i] = '_'
		}
	}
	return filepath.Join(dir, "prompt-"+string(b)+".json")
}

func readPromptCache(path string) (promptCache, bool) {
	data, err := os.ReadFile(path) //nolint:gosec // path is under the CLI's own config directory
	if err != nil {
		return promptCache{}, false
	}
	var c promptCache
	if json.Unmarshal(data, &c) != nil {
		return promptCache{}, false
	}
	switch c.Status {
	case promptOK, promptDegraded, promptDown, promptUnknown:
		return c, true
	}
	return promptCache{}, false
}

// writePromptCache uses a fresh temp name plus rename, so a reader never sees a half written file.
func writePromptCache(path string, c promptCache) {
	data, err := json.Marshal(c)
	if err != nil || os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return
	}
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return
	}
	tmp := f.Name()
	if _, werr := f.Write(data); werr != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return
	}
	if f.Close() != nil || os.Rename(tmp, path) != nil {
		_ = os.Remove(tmp)
	}
}

// promptView is the cached state as shown: stale or missing data is always unknown.
func promptView(c promptCache, found bool, ttl time.Duration, now time.Time) (status string, stale bool) {
	if !found {
		return promptUnknown, true
	}
	age := now.Sub(c.CheckedAt)
	if age < 0 || age > ttl {
		return promptUnknown, true
	}
	return c.Status, false
}

func promptSegment(st clistyle.Styler, uni bool, name, status string, stale bool) string {
	head := "lr:" + name + " "
	mark := func(sym, word string) string {
		if uni {
			return sym + " " + word
		}
		return word
	}
	switch {
	case stale:
		return head + st.Muted("?")
	case status == promptOK:
		return head + st.OK(mark("✓", "ok"))
	case status == promptDegraded:
		return head + st.Warn(mark("!", "degraded"))
	case status == promptDown:
		return head + st.Fail(mark("✗", "down"))
	}
	return head + st.Muted("? unknown")
}

func runPrompt(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 && args[0] == "init" {
		return runPromptInit(prog, args[1:], stdout, stderr)
	}
	fs := flag.NewFlagSet(prog+" prompt", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "plain", "output format: plain or json")
	jsonOut := fs.Bool("json", false, "shorthand for --format json")
	refresh := fs.Bool("refresh", false, "update the cached server health with one request, print nothing")
	noColor := fs.Bool("no-color", false, "disable color")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, promptUsage(prog)) }
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if *format != "plain" && *format != "json" {
		_, _ = fmt.Fprintf(stderr, "unknown --format %q, use plain or json\n", *format)
		return exitUsage
	}
	profile := resolveProfile("", lookupEnv)
	if resolveToken("", lookupEnv, prog, profile) == "" {
		return exitOK
	}
	dir, err := configDir(prog)
	if err != nil {
		return exitOK
	}
	path := promptCachePath(dir, profile)
	if *refresh {
		promptRefresh(prog, profile, path, lookupEnv)
		return exitOK
	}
	ttl := durationEnv(lookupEnv, envPromptTTL, defaultPromptTTL)
	c, found := readPromptCache(path)
	status, stale := promptView(c, found, ttl, time.Now())
	name := cleanPromptName(profile)
	// Kept from the earlier plain prompt: the team of the active context follows the profile.
	sc, _ := apiclient.ReadContext(prog, profile)
	if sc.Team != "" {
		name += "/" + cleanPromptName(sc.Team)
	}
	// A protected context gets a trailing ! so production is visible at a glance.
	if sc.Protected {
		name += "!"
	}
	if *jsonOut || *format == "json" {
		out := promptJSON{Profile: name, Status: status, Stale: stale}
		if found {
			out.CheckedAt = c.CheckedAt.UTC().Format(time.RFC3339)
		}
		data, _ := json.Marshal(out)
		_, _ = fmt.Fprintln(stdout, string(escapeC1(data)))
		return exitOK
	}
	rl := rawLookupEnv
	if rl == nil {
		rl = os.LookupEnv
	}
	mode := clistyle.DetectMode(clistyle.Lookup(rl), stdout, clistyle.Options{NoColor: noColorFlag || *noColor, CI: ciMode})
	_, _ = fmt.Fprintln(stdout, promptSegment(clistyle.New(mode, false), clistyle.UnicodeOK(clistyle.Lookup(rl)), name, status, stale))
	return exitOK
}

// promptRefresh never prints: the prompt must not show errors, so every failure only lands in the cache.
func promptRefresh(prog, profile, path string, lookupEnv func(string) (string, bool)) {
	now := time.Now().UTC()
	save := func(status string) {
		writePromptCache(path, promptCache{Profile: cleanPromptName(profile), Status: status, CheckedAt: now})
	}
	token := resolveToken("", lookupEnv, prog, profile)
	credURL, err := apiclient.ResolveAPIURLOrigin("", lookupEnv, prog, profile).ForCredentials(token, prog)
	if err != nil || apiclient.CheckCleartextHTTP(credURL.String(), false, lookupEnv) != nil {
		save(promptUnknown)
		return
	}
	timeout := durationEnv(lookupEnv, envPromptTimeout, defaultPromptTimeout)
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	_, err = NewClient(credURL.String(), token, apiclient.WithTimeout(timeout)).GetUpdates(ctx)
	save(promptStatusFor(err))
}

func promptStatusFor(err error) string {
	if err == nil {
		return promptOK
	}
	var apiErr *apiclient.APIError
	if errors.As(err, &apiErr) {
		// The server answered, so it is up; a rejected token or a 5xx is degraded.
		if apiErr.StatusCode >= http.StatusInternalServerError || apiErr.StatusCode == http.StatusUnauthorized || apiErr.StatusCode == http.StatusForbidden {
			return promptDegraded
		}
		return promptOK
	}
	return promptDown
}

func runPromptInit(prog string, args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		_, _ = fmt.Fprint(stderr, promptUsage(prog))
		return exitUsage
	}
	snip, ok := promptSnippet(prog, args[0])
	if !ok {
		_, _ = fmt.Fprintf(stderr, "unknown shell %q, use bash, zsh or fish\n", args[0])
		return exitUsage
	}
	_, _ = fmt.Fprint(stdout, snip)
	return exitOK
}

// The snippets refresh only when the segment shows a bare "?" (stale), and in the background, so the prompt never waits.
func promptSnippet(prog, shell string) (string, bool) {
	switch shell {
	case "bash":
		return fmt.Sprintf(`# add $LR_PROMPT to PS1, for example PS1='$LR_PROMPT \$ '
_lr_prompt() {
  LR_PROMPT=$(%[1]s prompt 2>/dev/null)
  case $LR_PROMPT in
    *' ?') ( %[1]s prompt --refresh >/dev/null 2>&1 & ) ;;
  esac
}
PROMPT_COMMAND="_lr_prompt${PROMPT_COMMAND:+;$PROMPT_COMMAND}"
`, prog), true
	case "zsh":
		return fmt.Sprintf(`# add $LR_PROMPT to PROMPT or RPROMPT, for example RPROMPT='$LR_PROMPT'
setopt prompt_subst
_lr_prompt() {
  LR_PROMPT=$(%[1]s prompt 2>/dev/null)
  case $LR_PROMPT in
    *' ?') ( %[1]s prompt --refresh >/dev/null 2>&1 & ) ;;
  esac
}
autoload -Uz add-zsh-hook
add-zsh-hook precmd _lr_prompt
`, prog), true
	case "fish":
		return fmt.Sprintf(`# call "echo $LR_PROMPT" from your fish_prompt or fish_right_prompt
function _lr_prompt --on-event fish_prompt
    set -g LR_PROMPT (%[1]s prompt 2>/dev/null)
    if string match -q -- '* ?' "$LR_PROMPT"
        %[1]s prompt --refresh >/dev/null 2>&1 &
        disown
    end
end
`, prog), true
	}
	return "", false
}

func promptUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s prompt [--format plain|json] [--no-color]
  %[1]s prompt --refresh
  %[1]s prompt init bash|zsh|fish

Prints one short segment for a shell prompt: the profile and the cached server
health (ok, degraded, down, or ? when the cache is missing or stale). It never
makes a network call. Nothing runs until you add the init snippet to your shell,
for example: eval "$(%[1]s prompt init bash)"

Flags:
  --format string  plain or json (default plain)
  --json           shorthand for --format json
  --refresh        update the cache with one request, print nothing
  --no-color       disable color

Environment:
  %[2]s  duration such as 120s before the cache counts as stale (default %[4]s)
  %[3]s  request timeout for --refresh (default %[5]s)
`, prog, envPromptTTL, envPromptTimeout, defaultPromptTTL, defaultPromptTimeout)
}
