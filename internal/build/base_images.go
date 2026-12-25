package build

import (
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/moby/buildkit/frontend/dockerfile/parser"
	"github.com/moby/buildkit/frontend/dockerfile/shell"
)

// ErrUntrustedDockerfile marks a Dockerfile whose image references cannot all be checked before the build.
var ErrUntrustedDockerfile = errors.New("this Dockerfile cannot be checked before the build")

var (
	varNameRe = regexp.MustCompile(`\$\{?([A-Za-z_][A-Za-z0-9_]*)`)
	argNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	// Older frontends do not know heredocs, so they would run lines the parser here reads as text.
	stockTagRe = regexp.MustCompile(`^(latest|labs|1(-labs)?|1\.([4-9]|[1-9][0-9]+)(\.[0-9]+)?(-labs)?)$`)
)

// builderArgs get their value from the builder, so a name that uses one is not known here.
var builderArgs = map[string]bool{
	"BUILDPLATFORM": true, "BUILDOS": true, "BUILDOSVERSION": true, "BUILDARCH": true, "BUILDVARIANT": true,
	"TARGETPLATFORM": true, "TARGETOS": true, "TARGETOSVERSION": true, "TARGETARCH": true, "TARGETVARIANT": true, "TARGETSTAGE": true,
}

func untrusted(format string, a ...any) error {
	// ref: 18fb8094c7e3
	return fmt.Errorf("%w: %s", ErrUntrustedDockerfile, fmt.Sprintf(format, a...))
}

// ExternalImages lists every image an untrusted Dockerfile reads, in any stage. It refuses what it
// cannot resolve exactly as the stock frontend would, so a caller can vet the whole list.
func ExternalImages(dockerfile string, args map[string]string) ([]string, error) {
	// BuildKit resolves a link inside the sent directory, this process on the host: they can differ.
	info, err := os.Lstat(dockerfile)
	if err != nil {
		return nil, untrusted("the Dockerfile cannot be read")
	}
	if !info.Mode().IsRegular() {
		return nil, untrusted("the Dockerfile must be a regular file, not a link")
	}
	dt, err := os.ReadFile(dockerfile) //nolint:gosec // path already confined to the build root by the caller
	if err != nil {
		return nil, untrusted("the Dockerfile cannot be read")
	}
	if _, ok := args["BUILDKIT_SYNTAX"]; ok {
		return nil, untrusted("the BUILDKIT_SYNTAX build argument is not allowed")
	}
	s := &imageScan{args: args, env: map[string]string{}, stages: map[string]bool{}, seen: map[string]bool{}}
	if ref, _, _, ok := parser.DetectSyntax(dt); ok {
		_, tag, _ := strings.Cut(ref, ":")
		if !stockFrontend(ref) || strings.Contains(ref, "@") || (tag != "" && !stockTagRe.MatchString(tag)) {
			return nil, untrusted("a custom # syntax= line is not allowed")
		}
		s.add(ref)
	}
	parsed, err := parser.Parse(strings.NewReader(string(dt)))
	if err != nil {
		return nil, untrusted("%v", err)
	}
	s.lex = shell.NewLex(parsed.EscapeToken)
	for _, n := range parsed.AST.Children {
		if err := s.instruction(n); err != nil {
			return nil, err
		}
	}
	return s.images, nil
}

type imageScan struct {
	lex     *shell.Lex
	args    map[string]string
	env     map[string]string
	stages  map[string]bool
	sawFrom bool
	seen    map[string]bool
	images  []string
}

func (s *imageScan) add(image string) {
	if image == "scratch" || s.seen[image] {
		return
	}
	s.seen[image] = true
	s.images = append(s.images, image)
}

func (s *imageScan) instruction(n *parser.Node) error {
	switch strings.ToLower(n.Value) {
	case "arg":
		if s.sawFrom {
			return nil
		}
		for a := n.Next; a != nil; a = a.Next {
			s.arg(a.Value)
		}
	case "from":
		return s.from(n)
	case "onbuild":
		// A stage built on this one runs the trigger in the same build.
		if n.Next != nil {
			for _, c := range n.Next.Children {
				if err := s.instruction(c); err != nil {
					return err
				}
			}
		}
	default:
		for _, f := range n.Flags {
			if err := s.flag(f); err != nil {
				return err
			}
		}
	}
	return nil
}

// arg records one ARG above the first FROM. One it cannot resolve is dropped, so using it is refused.
func (s *imageScan) arg(word string) {
	key, def, hasDefault := strings.Cut(word, "=")
	delete(s.env, key)
	if !argNameRe.MatchString(key) || builderArgs[key] {
		return
	}
	if v, ok := s.args[key]; ok {
		s.env[key] = v
		return
	}
	if !hasDefault {
		return
	}
	if v, err := s.expand(def); err == nil {
		s.env[key] = v
	}
}

func (s *imageScan) expand(word string) (string, error) {
	for _, m := range varNameRe.FindAllStringSubmatch(word, -1) {
		if _, ok := s.env[m[1]]; !ok {
			return "", untrusted("the value of %s in %q is not known before the build", m[1], word)
		}
	}
	env := make([]string, 0, len(s.env))
	for k, v := range s.env {
		env = append(env, k+"="+v)
	}
	out, _, err := s.lex.ProcessWord(word, shell.EnvsFromSlice(env))
	if err != nil {
		return "", untrusted("%v", err)
	}
	return out, nil
}

func (s *imageScan) from(n *parser.Node) error {
	s.sawFrom = true
	if n.Next == nil {
		return untrusted("a FROM line names no image")
	}
	image, err := s.expand(n.Next.Value)
	if err != nil {
		return err
	}
	if strings.TrimSpace(image) == "" {
		return untrusted("%q in a FROM line resolves to nothing", n.Next.Value)
	}
	if !s.stages[strings.ToLower(image)] {
		s.add(image)
	}
	if as := n.Next.Next; as != nil && as.Next != nil && strings.EqualFold(as.Value, "as") {
		s.stages[strings.ToLower(as.Next.Value)] = true
	}
	return nil
}

func (s *imageScan) flag(f string) error {
	name, value, _ := strings.Cut(f, "=")
	switch strings.ToLower(name) {
	case "--from":
		return s.source(value)
	case "--mount":
		fields, err := csv.NewReader(strings.NewReader(value)).Read()
		if err != nil {
			return untrusted("the mount %q cannot be read", value)
		}
		for _, field := range fields {
			if k, v, _ := strings.Cut(field, "="); strings.EqualFold(strings.TrimSpace(k), "from") {
				if err := s.source(v); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// source checks a COPY --from or mount from= value: a stage name, a stage number or an image.
func (s *imageScan) source(v string) error {
	if v == "" || strings.Contains(v, "$") {
		return untrusted("the source %q is not a plain stage or image name", v)
	}
	if _, err := strconv.Atoi(v); err == nil || s.stages[strings.ToLower(v)] {
		return nil
	}
	s.add(v)
	return nil
}
