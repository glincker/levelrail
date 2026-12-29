package mcptools

import "testing"

func TestWellKnownToolsAreClassified(t *testing.T) {
	want := map[string]Class{
		"get_domain_wellknown_files":   ClassRead,
		"set_domain_wellknown_file":    ClassMutate,
		"delete_domain_wellknown_file": ClassDestructive,
	}
	for name, class := range want {
		if got := toolTable[name].Class; got != class {
			t.Errorf("%s class = %s, want %s", name, got, class)
		}
	}
	for _, name := range []string{"set_domain_wellknown_file", "delete_domain_wellknown_file"} {
		if _, ok := writeSensitiveTools[name]; !ok {
			t.Errorf("%s must need write:sensitive, like its API route", name)
		}
	}
}
