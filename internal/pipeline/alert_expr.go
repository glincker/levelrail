package pipeline

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/glincker/levelrail/internal/store"
)

const alertExprPrefix = "trigger.alert."

// The order is the one shown in messages.
var alertExprFields = []string{"name", "severity", "app", "value", "fired_at"}

var alertRefRe = regexp.MustCompile(`\btrigger\.alert\b(\.[A-Za-z0-9_.-]*)?`)

// addAlertVars fills ${{ trigger.alert.* }}. Runs no alert started leave them unset, so they resolve empty.
func addAlertVars(v map[string]string, run store.PipelineRun) {
	// ref: aeaeccab292e
	a, ok := AlertOf(run)
	if !ok {
		return
	}
	for i, val := range []string{a.Rule, a.Severity, a.App, a.Value, a.FiredAt} {
		v[alertExprPrefix+alertExprFields[i]] = val
	}
}

// alertRefIssues rejects unknown trigger.alert fields, which would otherwise silently resolve empty.
func alertRefIssues(root *yaml.Node) []Issue {
	var out []Issue
	var walk func(n *yaml.Node, path []string)
	check := func(n *yaml.Node, path []string) {
		texts := []string{}
		if len(path) > 0 && path[len(path)-1] == "if" {
			texts = append(texts, n.Value)
		} else {
			for _, m := range exprRe.FindAllStringSubmatch(n.Value, -1) {
				texts = append(texts, m[1])
			}
		}
		for _, t := range texts {
			for _, m := range alertRefRe.FindAllStringSubmatch(t, -1) {
				if slices.Contains(alertExprFields, strings.TrimPrefix(m[1], ".")) {
					continue
				}
				out = append(out, Issue{Path: strings.Join(path, "."), Line: n.Line,
					Message: fmt.Sprintf("unknown field %q (known: %s%s)", m[0], alertExprPrefix, strings.Join(alertExprFields, ", "+alertExprPrefix))})
			}
		}
	}
	walk = func(n *yaml.Node, path []string) {
		switch n.Kind {
		case yaml.ScalarNode:
			check(n, path)
		case yaml.MappingNode:
			for i := 0; i+1 < len(n.Content); i += 2 {
				walk(n.Content[i+1], append(slices.Clone(path), n.Content[i].Value))
			}
		case yaml.SequenceNode:
			for i, c := range n.Content {
				walk(c, append(slices.Clone(path), strconv.Itoa(i)))
			}
		case yaml.DocumentNode:
			for _, c := range n.Content {
				walk(c, path)
			}
		}
	}
	if root != nil {
		walk(root, nil)
	}
	return out
}
