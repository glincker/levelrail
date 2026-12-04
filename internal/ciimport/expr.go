package ciimport

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/glincker/levelrail/internal/pipeline"
)

var (
	exprRe  = regexp.MustCompile(`\$\{\{\s*(.*?)\s*\}\}`)
	tokenRe = regexp.MustCompile(`^(\s+|'(?:[^']|'')*'|==|!=|&&|\|\||!|\(|\)|,|[A-Za-z0-9_][A-Za-z0-9_.-]*)`)
	identRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

var githubContext = map[string]string{
	"github.ref": "ref", "github.sha": "sha", "github.ref_name": "branch", "github.actor": "actor",
	"github.run_number": "run.number", "github.run_id": "run.id", "github.workflow": "pipeline",
	"github.event_name": "trigger", "true": "true", "false": "false",
}

var conditionFuncs = map[string]bool{"success": true, "failure": true, "cancelled": true, "always": true, "contains": true, "startsWith": true, "endsWith": true}

// scopeEnv is the env names an expression may read, the workflow and job env.
type scopeEnv map[string]string

// githubPath maps one context reference to the platform's name for it.
func (c *conv) githubPath(p string, env scopeEnv) (string, bool) {
	// ref: 467f3e81c4e5
	if v, ok := githubContext[p]; ok {
		return v, true
	}
	parts := strings.Split(p, ".")
	switch {
	case len(parts) == 2 && parts[0] == "matrix", len(parts) == 2 && parts[0] == "inputs":
		return p, true
	case len(parts) == 4 && strings.HasPrefix(p, "github.event.inputs."):
		return "inputs." + parts[3], true
	case len(parts) == 2 && parts[0] == "env":
		_, ok := env[parts[1]]
		return p, ok
	case len(parts) == 3 && parts[0] == "needs" && parts[2] == "result":
		return p, true
	case len(parts) == 2 && parts[0] == "secrets" && identRe.MatchString(parts[1]) && parts[1] != "GITHUB_TOKEN":
		c.secret(parts[1])
		return p, true
	}
	return "", false
}

// text rewrites every ${{ }} in s. ok is false when any of them has no
// equivalent; callers must then not use the result.
func (c *conv) text(s string, env scopeEnv, script bool) (string, []string) {
	var bad []string
	out := exprRe.ReplaceAllStringFunc(s, func(m string) string {
		inner := exprRe.FindStringSubmatch(m)[1]
		if name, ok := strings.CutPrefix(inner, "env."); ok && script && identRe.MatchString(name) {
			return "${" + name + "}"
		}
		v, ok := c.githubPath(inner, env)
		if !ok {
			bad = append(bad, inner)
			return ""
		}
		return "${{ " + v + " }}"
	})
	if len(bad) == 0 && strings.Contains(exprRe.ReplaceAllString(out, ""), "${{") {
		bad = append(bad, "multi line expression")
	}
	return out, bad
}

// condition translates an `if:` expression, adding the implicit success().
func (c *conv) condition(s string, env scopeEnv) (string, error) {
	s = strings.TrimSpace(s)
	if m := exprRe.FindStringSubmatch(s); m != nil && m[0] == s {
		s = m[1]
	}
	var toks []string
	for rest := s; rest != ""; {
		t := tokenRe.FindString(rest)
		if t == "" {
			return "", fmt.Errorf("operator or syntax with no equivalent")
		}
		rest = rest[len(t):]
		if strings.TrimSpace(t) != "" {
			toks = append(toks, t)
		}
	}
	var b strings.Builder
	status, event := false, strings.Contains(s, "github.event_name")
	for i, t := range toks {
		switch {
		case t[0] == '\'':
			if strings.Contains(t[1:len(t)-1], "'") {
				return "", fmt.Errorf("escaped quotes in a string")
			}
			if event && t == "'workflow_dispatch'" {
				t = "'manual'"
			}
		case i+1 < len(toks) && toks[i+1] == "(" && identRe.MatchString(t):
			if !conditionFuncs[t] {
				return "", fmt.Errorf("function %s() has no equivalent", t)
			}
			status = status || t == "success" || t == "failure" || t == "cancelled" || t == "always"
		case identRe.MatchString(t[:1]) || t[0] >= '0' && t[0] <= '9':
			v, ok := c.githubPath(t, env)
			if !ok || strings.HasPrefix(v, "secrets.") {
				return "", fmt.Errorf("%s is not available in conditions", t)
			}
			t = v
		}
		if t == "==" || t == "!=" || t == "&&" || t == "||" {
			t = " " + t + " "
		}
		if t == "," {
			t = ", "
		}
		b.WriteString(t)
	}
	out := b.String()
	if !status {
		out = "success() && (" + out + ")"
	}
	if err := pipeline.ValidateCondition(out); err != nil {
		return "", fmt.Errorf("the expression does not parse")
	}
	return out, nil
}
