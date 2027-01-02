package compose

import "fmt"

// The service fields variables are filled into.
const (
	FieldEnv        = "environment"
	FieldCommand    = "command"
	FieldEntrypoint = "entrypoint"
	FieldUser       = "user"
	FieldWorkingDir = "working_dir"
	FieldImage      = "image"
	FieldLabels     = "labels"
	FieldRestart    = "restart"
	FieldScale      = "scale"
	FieldPorts      = "ports"
)

// FieldRef is one place variables fill. Key names the env or label entry, so an entry called
// command is never taken for the command field.
type FieldRef struct {
	Service, Field, Key string
}

// Filled is what one field produced.
type Filled struct {
	// Text is the output, one entry per argv item.
	Text []string
	// Reads holds every variable the field consulted, true when its value was written out.
	Reads map[string]bool
	// Failed means part of the field has no output, so Text must not be compared.
	Failed bool
}

// Filled lists what ResolveMagicVars has filled so far, including on a run that then failed.
func (f *File) Filled() map[FieldRef]Filled { return f.filled }

// FilledWith resolves f with vars only to learn what each field produces; f is consumed. It is
// nil when f cannot be resolved, so callers trust nothing.
func (f *File) FilledWith(vars map[string]string) map[FieldRef]Filled {
	// ref: dda9c34c578a
	f.InterpVars = vars
	_, _, err := ResolveMagicVars(f,
		func(string, string, int) (string, error) { return "generated", nil },
		func(string, string, string) error { return nil })
	if err != nil {
		return nil
	}
	return f.filled
}

// fill is the only way a service value takes variables, so every read is recorded.
func (f *File) fill(ref FieldRef, location, value string) (string, error) {
	got := f.filled[ref]
	out, err := interpolation{
		vars:     f.InterpVars,
		keepBare: ref.Field == FieldCommand || ref.Field == FieldEntrypoint,
		warn: func(w string) {
			f.InterpWarnings = append(f.InterpWarnings, fmt.Sprintf("service %q: %s: %s", ref.Service, location, w))
		},
		used: func(name string, wrote bool) {
			if got.Reads == nil {
				got.Reads = map[string]bool{}
			}
			got.Reads[name] = got.Reads[name] || wrote
		},
	}.run(value)
	if err != nil {
		got.Failed = true
	} else {
		got.Text = append(got.Text, out)
	}
	if f.filled == nil {
		f.filled = map[FieldRef]Filled{}
	}
	f.filled[ref] = got
	if err != nil {
		return "", fmt.Errorf("service %q: %s: %w", ref.Service, location, err)
	}
	return out, nil
}
