package pipeline

import (
	"fmt"
	"regexp"
	"strings"
)

var exprRe = regexp.MustCompile(`\$\{\{\s*(.*?)\s*\}\}`)

// expandTemplates replaces every `uses: template/<name>` step with the
// template's steps, substituting ${{ inputs.<param> }} statically. Templates
// may call other templates within the limits of templateBudget.
func expandTemplates(def *Definition) error {
	if err := checkTemplateCycles(def.Templates); err != nil {
		return err
	}
	budget := newTemplateBudget()
	for key, job := range def.Jobs {
		if job == nil {
			return fmt.Errorf("pipeline: job %q is empty", key)
		}
		steps, err := expandSteps(def, key, job.Steps, budget)
		if err != nil {
			return err
		}
		finally, err := expandSteps(def, key, job.Finally, budget)
		if err != nil {
			return err
		}
		job.Steps, job.Finally = steps, finally
	}
	return nil
}

func expandSteps(def *Definition, key string, in []Step, budget *templateBudget) ([]Step, error) {
	var out []Step
	for i, s := range in {
		if !strings.HasPrefix(s.Uses, TemplatePrefix) {
			out = append(out, s)
			continue
		}
		steps, err := expandCall(def, s, 1, budget)
		if err != nil {
			return nil, fmt.Errorf("pipeline: job %q step %d: %w", key, i, err)
		}
		out = append(out, steps...)
	}
	return out, nil
}

func substituteInputs(s Step, inputs map[string]string, budget *templateBudget) Step {
	sub := func(v string) string {
		charged := 0
		out := exprRe.ReplaceAllStringFunc(v, func(m string) string {
			inner := strings.TrimSpace(exprRe.FindStringSubmatch(m)[1])
			if name, ok := strings.CutPrefix(inner, "inputs."); ok {
				if val, ok := inputs[name]; ok {
					if !budget.take(len(val)) {
						return ""
					}
					charged += len(val)
					return val
				}
			}
			return m
		})
		// Literal template text is copied on every call, so it counts too.
		if budget.bytes >= 0 && !budget.take(len(out)-charged) {
			return ""
		}
		return out
	}
	s.Run = sub(s.Run)
	s.Name = sub(s.Name)
	s.If = sub(s.If)
	s.With = mapValues(s.With, sub)
	s.Env = mapValues(s.Env, sub)
	return s
}

func mapValues(m map[string]string, f func(string) string) map[string]string {
	if m == nil {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = f(v)
	}
	return out
}
