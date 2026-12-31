package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/glincker/levelrail/internal/clitree"
)

const (
	// Names a previous command saw stay useful for a few minutes, then a wrong guess is worse than none.
	envSuggestNamesTTL     = "APP_SUGGEST_NAMES_TTL"
	defaultSuggestNamesTTL = 5 * time.Minute
	suggestNamesFile       = "suggest-names.json"
)

type suggestNamesEntry struct {
	At    time.Time `json:"at"`
	Names []string  `json:"names"`
	// Tried is when a background refresh was last started, so a dead server is not retried on every Tab.
	Tried time.Time `json:"tried,omitzero"`
}

const (
	envSuggestNameMaxLen     = "APP_SUGGEST_NAME_MAX_LEN"
	defaultSuggestNameMaxLen = 253
	envSuggestNamesMax       = "APP_SUGGEST_NAMES_MAX"
	defaultSuggestNamesMax   = 500
)

// suggestNamesMu serializes the read-modify-write of the cache file inside one process.
var suggestNamesMu sync.Mutex

// suggestKey scopes cached names to the profile and the server it points at, so a context switch never shows foreign names.
func suggestKey(prog, profile string, lookupEnv func(string) (string, bool)) string {
	return profile + "@" + resolveAPIURL("", lookupEnv, prog, profile)
}

// sanitizeNames keeps only printable single-token names within the caps, because a hostile server can send escapes.
func sanitizeNames(names []string, lookupEnv func(string) (string, bool)) []string {
	maxLen := intEnv(lookupEnv, envSuggestNameMaxLen, defaultSuggestNameMaxLen)
	maxCount := intEnv(lookupEnv, envSuggestNamesMax, defaultSuggestNamesMax)
	var out []string
	for _, n := range names {
		if n == "" || len(n) > maxLen || strings.IndexFunc(n, func(r rune) bool { return !unicode.IsPrint(r) || unicode.IsSpace(r) }) >= 0 {
			continue
		}
		out = append(out, n)
		if len(out) >= maxCount {
			break
		}
	}
	return out
}

func intEnv(lookupEnv func(string) (string, bool), key string, def int) int {
	if raw, ok := lookupEnv(key); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && n > 0 {
			return n
		}
	}
	return def
}

// recordSuggestNames saves the names a successful command just saw, per key (profile and server) and kind.
func recordSuggestNames(prog, key, kind string, names []string, now time.Time) {
	if len(names) == 0 {
		return
	}
	updateSuggestEntry(prog, key, kind, func(e *suggestNamesEntry) {
		e.At, e.Names = now, names
	})
}

// markRefreshTried stamps the attempt before the child starts, even when the cache is empty.
func markRefreshTried(prog, key, kind string, now time.Time) {
	updateSuggestEntry(prog, key, kind, func(e *suggestNamesEntry) { e.Tried = now })
}

func updateSuggestEntry(prog, key, kind string, mutate func(*suggestNamesEntry)) {
	dir, err := configDir(prog)
	if err != nil {
		return
	}
	suggestNamesMu.Lock()
	defer suggestNamesMu.Unlock()
	path := filepath.Join(dir, suggestNamesFile)
	all := readSuggestNames(path)
	if all[key] == nil {
		all[key] = map[string]suggestNamesEntry{}
	}
	e := all[key][kind]
	mutate(&e)
	all[key][kind] = e
	raw, err := json.Marshal(all)
	if err != nil || os.MkdirAll(dir, 0o700) != nil {
		return
	}
	// Temp file plus rename so a Tab press never reads a half-written cache.
	tmp, err := os.CreateTemp(dir, suggestNamesFile+".*")
	if err != nil {
		return
	}
	_, werr := tmp.Write(raw)
	cerr := tmp.Close()
	if werr != nil || cerr != nil || os.Chmod(tmp.Name(), 0o600) != nil || os.Rename(tmp.Name(), path) != nil {
		_ = os.Remove(tmp.Name())
	}
}

func readSuggestNames(path string) map[string]map[string]suggestNamesEntry {
	all := map[string]map[string]suggestNamesEntry{}
	raw, err := os.ReadFile(path) //nolint:gosec // path is under the CLI's own config directory
	if err != nil || json.Unmarshal(raw, &all) != nil || all == nil {
		return map[string]map[string]suggestNamesEntry{}
	}
	return all
}

// cachedSuggestNames reads the saved names only. It never calls the server, so a hint can neither block nor fail.
func cachedSuggestNames(prog, key, kind string, lookupEnv func(string) (string, bool), now time.Time) []string {
	dir, err := configDir(prog)
	if err != nil {
		return nil
	}
	e, ok := readSuggestNames(filepath.Join(dir, suggestNamesFile))[key][kind]
	if !ok || now.Sub(e.At) > durationEnv(lookupEnv, envSuggestNamesTTL, defaultSuggestNamesTTL) {
		return nil
	}
	return sanitizeNames(e.Names, lookupEnv)
}

// valueHint suggests a saved name close to a positional argument the server did not know.
// Empty without a not-found error, a cache, or a near match.
func valueHint(prog string, args []string, stderrText string, lookupEnv func(string) (string, bool), now time.Time) string {
	if !strings.Contains(strings.ToLower(stderrText), "not found") {
		return ""
	}
	profile := resolveProfile("", lookupEnv)
	for i, a := range args {
		if a == "--profile" && i+1 < len(args) {
			profile = args[i+1]
		}
	}
	key := suggestKey(prog, profile, lookupEnv)
	var path []string
	subs := clitree.Tree
	for _, a := range args {
		n, ok := subs[a]
		if !ok || strings.HasPrefix(a, "-") {
			break
		}
		path = append(path, a)
		if n == nil {
			break
		}
		subs = n.Subs
	}
	kinds := []string{kindApps, kindProjects, kindEnvs, kindNodes, kindDomains}
	// A database verb names a database, so an app or domain of a similar name is never the fix.
	if len(path) > 0 && path[0] == kindDatabases {
		kinds = []string{kindDatabases, kindProjects, kindEnvs, kindNodes}
	}
	for _, a := range args[len(path):] {
		if strings.HasPrefix(a, "-") || a == "" {
			continue
		}
		for _, kind := range kinds {
			names := cachedSuggestNames(prog, key, kind, lookupEnv, now)
			if len(names) == 0 || containsString(names, a) {
				continue
			}
			if m := closestMatchesOpt(names, a, false); len(m) > 0 {
				full := strings.Join(append(append([]string{prog}, path...), m[0]), " ")
				return fmt.Sprintf("did you mean: %s?\n", full)
			}
		}
	}
	return ""
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// cliProg is the binary name for empty-result hints that have no prog argument.
var cliProg = "levelrail-cli"

// closestMatches returns up to three candidates near got, best first. The
// allowed distance scales with length so short verbs do not match noise.
func closestMatches(candidates []string, got string) []string {
	return closestMatchesOpt(candidates, got, true)
}

// closestMatchesOpt is closestMatches; prefix false keeps only close edits, not longer names that start with got.
func closestMatchesOpt(candidates []string, got string, prefix bool) []string {
	limit := 1
	switch {
	case len(got) >= 8:
		limit = 3
	case len(got) >= 4:
		limit = 2
	}
	type scored struct {
		name string
		dist int
	}
	var hits []scored
	seen := map[string]bool{}
	for _, c := range candidates {
		if seen[c] {
			continue
		}
		seen[c] = true
		d := editDistance(strings.ToLower(got), strings.ToLower(c))
		if d == 2 && sameLetters(got, c) {
			d = 1 // a swapped pair of letters is one typo
		}
		if d <= limit || (prefix && len(got) >= 3 && strings.HasPrefix(c, got)) {
			hits = append(hits, scored{c, d})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].dist != hits[j].dist {
			return hits[i].dist < hits[j].dist
		}
		return hits[i].name < hits[j].name
	})
	var out []string
	for _, h := range hits {
		if len(out) == 3 {
			break
		}
		out = append(out, h.name)
	}
	return out
}

// verbCandidates lists the verbs the command tree accepts under path.
func verbCandidates(path []string) []string {
	subs := clitree.Tree
	for _, p := range path {
		n := subs[p]
		if n == nil {
			return nil
		}
		subs = n.Subs
	}
	names := make([]string, 0, len(subs))
	for name := range subs {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// unknownVerbHint is the shared next-step text for a mistyped verb: a
// did-you-mean line when something is close, then where to look next.
func unknownVerbHint(prog string, path []string, got string) string {
	return unknownVerbHintOpt(prog, path, got, true)
}

func unknownVerbHintOpt(prog string, path []string, got string, prefix bool) string {
	var b strings.Builder
	if m := closestMatchesOpt(verbCandidates(path), got, prefix); len(m) > 0 {
		full := strings.TrimSpace(strings.Join(path, " "))
		if full != "" {
			full += " "
		}
		opts := make([]string, len(m))
		for i, s := range m {
			opts[i] = prog + " " + full + s
		}
		fmt.Fprintf(&b, "did you mean: %s?\n", strings.Join(opts, ", "))
	}
	helpPath := strings.TrimSpace(strings.Join(path, " "))
	if helpPath != "" {
		helpPath += " "
	}
	fmt.Fprintf(&b, "next step: run %s %s--help to list the available commands\n", prog, helpPath)
	return b.String()
}

// unknownCommandHint extends the top-level hint: when the typed noun is
// close to a real one and the next word is a verb of it, suggest the pair.
func unknownCommandHint(prog string, args []string, prefix bool) string {
	if len(args) > 1 && !strings.HasPrefix(args[1], "-") {
		for _, noun := range closestMatchesOpt(verbCandidates(nil), args[0], prefix) {
			for _, v := range verbCandidates([]string{noun}) {
				if v == args[1] {
					return fmt.Sprintf("did you mean: %s %s %s?\n", prog, noun, v) +
						fmt.Sprintf("next step: run %s %s --help to list the available commands\n", prog, noun)
				}
			}
		}
	}
	return unknownVerbHintOpt(prog, nil, args[0], prefix)
}

var (
	badFlagRe  = regexp.MustCompile(`flag provided but not defined: -{1,2}([A-Za-z0-9][\w.-]*)`)
	usageFlagR = regexp.MustCompile(`(?m)^\s+-{1,2}([A-Za-z0-9][\w.-]*)`)
)

// hintWriter passes stderr through and remembers the tail, so a stdlib
// "flag provided but not defined" can be followed by a did-you-mean line
// built from the flags the command's own usage just listed.
type hintWriter struct {
	mu   sync.Mutex
	dst  io.Writer
	seen []byte
}

const hintWriterCap = 64 << 10

func (h *hintWriter) Write(p []byte) (int, error) {
	h.mu.Lock()
	if len(h.seen) < hintWriterCap {
		h.seen = append(h.seen, p...)
	}
	h.mu.Unlock()
	if out := rewriteLegacyUnknown(h.dst, cliProg, p); len(out) != len(p) || string(out) != string(p) {
		_, err := h.dst.Write(out)
		return len(p), err
	}
	return h.dst.Write(p)
}

func (h *hintWriter) text() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return string(h.seen)
}

// flagHint is empty unless the recorded stderr holds a rejected flag.
func (h *hintWriter) flagHint(prog string, args []string) (bad string, hint string) {
	h.mu.Lock()
	text := string(h.seen)
	h.mu.Unlock()
	m := badFlagRe.FindStringSubmatchIndex(text)
	if m == nil {
		return "", ""
	}
	bad = text[m[2]:m[3]]
	var known []string
	for _, f := range usageFlagR.FindAllStringSubmatch(text[m[1]:], -1) {
		known = append(known, f[1])
	}
	var b strings.Builder
	if near := closestMatches(known, bad); len(near) > 0 {
		for i := range near {
			near[i] = "--" + near[i]
		}
		fmt.Fprintf(&b, "did you mean: %s?\n", strings.Join(near, ", "))
	}
	var verbs []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			break
		}
		verbs = append(verbs, a)
	}
	fmt.Fprintf(&b, "next step: run %s %s --help to see every flag\n", prog, strings.Join(verbs, " "))
	return bad, b.String()
}

// emptyHint turns a bare "no X" into a next step; when a project scope is
// active it also says how to see every project.
func emptyHint(noun, createCmd string) string {
	msg := fmt.Sprintf("no %s yet: run %s %s", noun, cliProg, createCmd)
	if p := scopeFlags.Project; p != "" && p != allProjectsMarker {
		msg = fmt.Sprintf("no %s in project %q: add -A to list every project, or run %s %s", noun, p, cliProg, createCmd)
	}
	return msg
}

// emptyNextStep is emptyHint for lists that are not project scoped.
func emptyNextStep(noun, cmd string) string {
	return fmt.Sprintf("no %s yet: run %s %s", noun, cliProg, cmd)
}

// undoHint is the one-line text-mode tail naming the exact command that
// reverses a state change; args are shell-quoted when they need it.
func undoHint(prog string, args ...string) string {
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = shellWord(a)
	}
	return fmt.Sprintf("undo: %s %s\n", prog, strings.Join(parts, " "))
}

// shellWord single-quotes a word that holds anything outside a safe set.
func shellWord(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-./:@=,") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func sameLetters(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	x, y := []byte(strings.ToLower(a)), []byte(strings.ToLower(b))
	sort.Slice(x, func(i, j int) bool { return x[i] < x[j] })
	sort.Slice(y, func(i, j int) bool { return y[i] < y[j] })
	return string(x) == string(y)
}

// errorNextStep is the one-line text-mode tail for the most common API
// failures; empty when no generic advice fits.
func errorNextStep(status int) string {
	switch status {
	case http.StatusUnauthorized:
		return cliProg + " login, or pass --token"
	case http.StatusForbidden:
		return "this token lacks the ability named above; use a token that has it, " + cliProg + " whoami shows what the current one can do"
	case http.StatusNotFound:
		return "check the name with the list verb, for example " + cliProg + " apps list"
	case http.StatusUnprocessableEntity, http.StatusBadRequest:
		return "fix the flagged input and retry, see the verb's --help"
	}
	return ""
}

// errorNextStepFor narrows the 404 advice to the resource named in the error text,
// so a missing template or node does not point at the apps list.
func errorNextStepFor(status int, msg string) string {
	// A missing route is not a mistyped name: the URL may be another server, or an older one.
	if status == http.StatusNotFound && isUnroutedReply(msg) {
		return "check that --api-url is your Levelrail server and is up to date, then run " + cliProg + " doctor"
	}
	// A refused password or code is not about the token.
	if status == http.StatusForbidden && (strings.Contains(msg, "password or code is not correct") || strings.Contains(msg, "enter the authenticator code")) {
		return "run the command again with your password and a current authenticator or recovery code"
	}
	if status == http.StatusNotFound {
		switch {
		case strings.Contains(msg, "monitors are off"):
			return ""
		case strings.Contains(msg, "provider is not linked"):
			return "check what is linked with " + cliProg + " auth linked"
		case strings.Contains(msg, "template"):
			return "check the name with " + cliProg + " templates list"
		case strings.Contains(msg, "zone"):
			return "check the zone with " + cliProg + " nodes zones"
		case strings.Contains(msg, "node"):
			return "check the node id with " + cliProg + " nodes list"
		case strings.Contains(msg, "database"):
			return "check the name with " + cliProg + " databases list"
		case strings.Contains(msg, "project"):
			return "check the name with " + cliProg + " projects list"
		case strings.Contains(msg, "deploy attempt"), strings.Contains(msg, "deployment"):
			return "check the deploy id with " + cliProg + " deploys list"
		}
	}
	switch status {
	case http.StatusConflict:
		return "the current state blocks this change; look at it with " + cliProg + " status --apps, then retry"
	case http.StatusTooManyRequests:
		return "too many requests, wait a moment and run the same command again"
	case http.StatusNotImplemented:
		return "this server does not have that feature turned on, see " + cliProg + " doctor"
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return "the server may be restarting: retry in a moment, then run " + cliProg + " doctor"
	}
	return errorNextStep(status)
}

// isUnroutedReply reports a 404 body the API never sends for a missing resource.
func isUnroutedReply(msg string) bool {
	low := strings.ToLower(msg)
	for _, m := range []string{"404 page not found", "<html", "<!doctype", "(empty response body)", "returned 404: {", "cannot get /", "cannot post /", "cannot delete /"} {
		if strings.Contains(low, m) {
			return true
		}
	}
	return strings.HasSuffix(msg, "returned 404: Not Found")
}

// failedRolloutNext lists what to run after a failed rollout: the app view, then its errors.
func failedRolloutNext(prog, name string) string {
	app := shellWord(name)
	return fmt.Sprintf("next: %[1]s status %[2]s\nnext: %[1]s logs %[2]s --level error --since 1h\n", prog, app)
}

// splitInlineNext separates a trailing ". next: ..." step from an error message
// so it prints on its own line like every other next step.
func splitInlineNext(msg string) (string, string) {
	if i := strings.Index(msg, ". next: "); i >= 0 {
		return msg[:i], msg[i+len(". next: "):]
	}
	return msg, ""
}

// errorHasGuidance reports whether the error text already says what to do,
// so a generic footer would only add noise (login and approval flows).
func errorHasGuidance(msg string) bool {
	for _, m := range []string{"approve at", "run on", "fix:", "hint:", "http://", "https://", "login"} {
		if strings.Contains(msg, m) {
			return true
		}
	}
	return false
}

// isKnownVerb reports whether name is a top level verb in the command tree.
func isKnownVerb(name string) bool {
	_, ok := clitree.Tree[name]
	return ok
}
