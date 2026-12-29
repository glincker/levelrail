package main

import (
	"bytes"
	"fmt"
	"io"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/clitree"
	"github.com/glincker/levelrail/internal/experimental"
)

// answeringHelp stops the help answer from intercepting its own run of the command.
var answeringHelp bool

var (
	helpShapeRe  = regexp.MustCompile(`(?im)usage|^\s+-[a-z-]`)
	helpFailedRe = regexp.MustCompile(`(?i)unknown (\S+ ){0,3}(sub)?command|unknown (flag|verb|shell|runtime)|dial tcp|connection refused|(?m)^error:`)
)

// wantsHelp reports whether args end in a help flag for a command we know.
func wantsHelp(args []string) bool {
	if len(args) < 2 || !isHelpArg(args[len(args)-1]) || slices.Contains(args, "--") {
		return false
	}
	_, known := clitree.Tree[args[0]]
	return known || args[0] == "help"
}

// helpPath walks the command tree over the leading words. typo is true when a
// group is followed by a word it does not have.
func helpPath(args []string) (path []string, subs map[string]*clitree.Node, typo bool) {
	subs = clitree.Tree
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			break
		}
		node, ok := subs[a]
		if !ok {
			return path, subs, len(path) > 0 && len(subs) > 0
		}
		path = append(path, a)
		if node == nil {
			return path, nil, false
		}
		subs = node.Subs
	}
	return path, subs, false
}

// answerHelp is the one place help is answered. The command's own help wins;
// when it has none, help is built from the usage list and the command tree.
func answerHelp(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	answeringHelp = true
	defer func() { answeringHelp = false }()
	var out, errOut bytes.Buffer
	code := runDispatch(prog, args, &out, &errOut, lookupEnv)

	path, subs, typo := helpPath(args)
	if len(path) == 0 {
		path = args[:1]
	}
	text := out.String() + errOut.String()
	own := !helpFailedRe.MatchString(text) &&
		(helpShapeRe.MatchString(text) || strings.Contains(text, prog+" "+strings.Join(path, " ")))
	switch {
	case own:
		_, _ = stdout.Write(out.Bytes())
		_, _ = stderr.Write(errOut.Bytes())
	// A handler that rejects the help flag itself knows the words before it.
	case typo && !strings.Contains(text, `"`+args[len(args)-1]+`"`):
		_, _ = stdout.Write(out.Bytes())
		_, _ = stderr.Write(errOut.Bytes())
		return code
	case strings.Contains(text, "Usage:\n"):
		// An error followed by the group's usage: the usage is the answer.
		_, _ = fmt.Fprint(stdout, text[strings.Index(text, "Usage:\n"):])
	default:
		_, _ = fmt.Fprint(stdout, generatedHelp(prog, path, subs))
	}
	if f, gated := experimentalFeatureFor(args[:len(args)-1]); gated && !experimental.Enabled(f) {
		_, _ = fmt.Fprintf(stderr, "%s: %s: %s\n", prog, args[0], experimental.DisabledMessage(f))
	}
	return exitOK
}

func generatedHelp(prog string, path []string, subs map[string]*clitree.Node) string {
	var b strings.Builder
	name := prog + " " + strings.Join(path, " ")
	b.WriteString("Usage:\n")
	lines := usageLinesFor(prog, path)
	if len(lines) == 0 {
		lines = []string{"  " + name + " [flags]"}
		if len(subs) > 0 {
			lines = []string{"  " + name + " <subcommand> [flags]"}
		}
	}
	b.WriteString(strings.Join(lines, "\n") + "\n")
	if len(subs) > 0 {
		names := make([]string, 0, len(subs))
		for n := range subs {
			names = append(names, n)
		}
		sort.Strings(names)
		b.WriteString("\nSubcommands:\n")
		for _, n := range names {
			line := fmt.Sprintf("  %-22s %s", n, subSummary(prog, append(slices.Clone(path), n)))
			b.WriteString(strings.TrimRight(line, " ") + "\n")
		}
		fmt.Fprintf(&b, "\nRun \"%s <subcommand> --help\" for its flags.\n", name)
	}
	return b.String()
}

// subSummary reads the usage list, not the command registry: building that runs every command's help and would recurse.
func subSummary(prog string, path []string) string {
	for _, line := range usageLinesFor(prog, path) {
		// A shared "list|get" line describes the group, not this one command.
		if strings.Fields(line)[len(path)] != path[len(path)-1] {
			continue
		}
		if parts := usageGapRe.Split(strings.TrimSpace(line), 2); len(parts) == 2 {
			return parts[1]
		}
	}
	return ""
}

// usageLinesFor picks the lines of the full usage list that start with path,
// reading a|b as either word.
func usageLinesFor(prog string, path []string) []string {
	var out []string
	for _, line := range strings.Split(rootUsage(prog), "\n") {
		words := strings.Fields(line)
		if len(words) <= len(path) || words[0] != prog {
			continue
		}
		match := true
		for i, want := range path {
			match = match && slices.Contains(strings.Split(words[i+1], "|"), want)
		}
		if match {
			out = append(out, line)
		}
	}
	return out
}
