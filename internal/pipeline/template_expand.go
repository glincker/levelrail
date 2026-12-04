package pipeline

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
)

const (
	envTemplateDepth = "APP_PIPELINE_TEMPLATE_MAX_DEPTH"
	envTemplateSteps = "APP_PIPELINE_TEMPLATE_MAX_STEPS"
	envTemplateBytes = "APP_PIPELINE_TEMPLATE_MAX_BYTES"

	defaultTemplateDepth = 5
	defaultTemplateSteps = 500
	defaultTemplateBytes = 4 << 20
)

// templateBudget is shared by a whole definition, so nesting cannot multiply
// its way past a limit one call at a time.
type templateBudget struct {
	maxDepth, maxSteps, maxBytes int
	steps, bytes                 int
}

func newTemplateBudget() *templateBudget {
	// ref: 836989cfc269
	limit := func(key string, def int) int {
		if n, err := strconv.Atoi(os.Getenv(key)); err == nil && n > 0 {
			return n
		}
		return def
	}
	b := &templateBudget{
		maxDepth: limit(envTemplateDepth, defaultTemplateDepth),
		maxSteps: limit(envTemplateSteps, defaultTemplateSteps),
		maxBytes: limit(envTemplateBytes, defaultTemplateBytes),
	}
	b.steps, b.bytes = b.maxSteps, b.maxBytes
	return b
}

func (b *templateBudget) step() error {
	if b.steps <= 0 {
		return fmt.Errorf("templates produce more than %d expanded steps (%s)", b.maxSteps, envTemplateSteps)
	}
	b.steps--
	return nil
}

// take charges n expanded bytes; false once the budget is spent.
func (b *templateBudget) take(n int) bool {
	if n > b.bytes {
		b.bytes = -1
		return false
	}
	b.bytes -= n
	return true
}

func (b *templateBudget) sizeErr() error {
	if b.bytes >= 0 {
		return nil
	}
	return fmt.Errorf("templates exceed the expanded size limit of %d bytes (%s)", b.maxBytes, envTemplateBytes)
}

// checkTemplateCycles walks every declared template, used or not.
func checkTemplateCycles(templates map[string]Template) error {
	done := map[string]bool{}
	var walk func(name string, path []string) error
	walk = func(name string, path []string) error {
		if slices.Contains(path, name) {
			return fmt.Errorf("pipeline: template cycle: %s", strings.Join(append(path, name), " -> "))
		}
		if done[name] {
			return nil
		}
		for _, s := range templates[name].Steps {
			if next, ok := strings.CutPrefix(s.Uses, TemplatePrefix); ok {
				if _, known := templates[next]; !known {
					return fmt.Errorf("pipeline: template %q: unknown template %q", name, next)
				}
				if err := walk(next, append(path, name)); err != nil {
					return err
				}
			}
		}
		done[name] = true
		return nil
	}
	names := make([]string, 0, len(templates))
	for name := range templates {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if err := walk(name, nil); err != nil {
			return err
		}
	}
	return nil
}

// expandCall returns the flat steps of one `uses: template/<name>` step.
// Cycles are rejected before this runs, so recursion terminates.
func expandCall(def *Definition, call Step, depth int, b *templateBudget) ([]Step, error) {
	name := strings.TrimPrefix(call.Uses, TemplatePrefix)
	t, ok := def.Templates[name]
	if !ok {
		return nil, fmt.Errorf("unknown template %q", name)
	}
	if depth > b.maxDepth {
		return nil, fmt.Errorf("template %q exceeds the nesting depth of %d (%s)", name, b.maxDepth, envTemplateDepth)
	}
	for _, p := range t.Params {
		if _, ok := call.With[p]; !ok {
			return nil, fmt.Errorf("template %q needs parameter %q", name, p)
		}
	}
	var out []Step
	for _, ts := range t.Steps {
		if err := b.step(); err != nil {
			return nil, err
		}
		s := substituteInputs(ts, call.With, b)
		if err := b.sizeErr(); err != nil {
			return nil, err
		}
		if !strings.HasPrefix(s.Uses, TemplatePrefix) {
			out = append(out, s)
			continue
		}
		nested, err := expandCall(def, s, depth+1, b)
		if err != nil {
			return nil, err
		}
		out = append(out, nested...)
	}
	return out, nil
}
