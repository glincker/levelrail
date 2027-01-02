package proxyroutes

import (
	"bytes"
	"sort"
)

// File is one desired managed file.
type File struct {
	Domain  string
	Name    string
	Content []byte
}

// Outcome is what happened to one desired file.
type Outcome struct {
	Domain string
	Name   string
	// Changed is true when the file was created or its content replaced.
	Changed bool
	Err     error
}

// Removal is one managed file that is no longer wanted.
type Removal struct {
	Domain string
	Name   string
	Err    error
}

// ApplyResult is the outcome of one Apply pass.
type ApplyResult struct {
	Files   []Outcome
	Removed []Removal
	Foreign []string
}

// Apply converges the directory on want: writes missing or different files,
// leaves identical ones alone, and removes managed files neither wanted nor
// in keep. Safe to repeat after an interruption; files it did not write are
// never touched.
func Apply(d *Dir, want []File, keep map[string]bool) (ApplyResult, error) {
	have, foreign, err := d.Managed()
	if err != nil {
		return ApplyResult{}, err
	}
	return applyTo(d, have, foreign, want, keep), nil
}

// applyTo is Apply on an already read directory listing.
func applyTo(d *Dir, have map[string][]byte, foreign []string, want []File, keep map[string]bool) ApplyResult {
	res := ApplyResult{Foreign: foreign}
	wanted := make(map[string]bool, len(want))
	for _, f := range want {
		wanted[f.Name] = true
		out := Outcome{Domain: f.Domain, Name: f.Name}
		if differs(have, f) {
			out.Err = d.Write(f.Name, f.Content)
			out.Changed = out.Err == nil
		}
		res.Files = append(res.Files, out)
	}
	for _, name := range unwanted(have, wanted, keep) {
		res.Removed = append(res.Removed, Removal{Domain: d.DomainOf(name), Name: name, Err: d.Remove(name)})
	}
	return res
}

func differs(have map[string][]byte, f File) bool {
	cur, ok := have[f.Name]
	return !ok || !bytes.Equal(cur, f.Content)
}

// unwanted lists, sorted, the managed files to remove.
func unwanted(have map[string][]byte, wanted, keep map[string]bool) []string {
	names := make([]string, 0, len(have))
	for name := range have {
		if !wanted[name] && !keep[name] {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}
