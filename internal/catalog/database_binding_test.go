package catalog_test

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/catalog"
	"github.com/glincker/levelrail/internal/compose"
)

func TestDatabaseBindingsApply(t *testing.T) {
	fields := map[string]bool{"url": true, "host": true, "port": true, "username": true, "database": true, "password": true}
	bindings := catalog.DatabaseBindings()
	if len(bindings) == 0 {
		t.Fatal("no database bindings")
	}
	for id, b := range bindings {
		tpl, ok := catalog.TemplateByID(id)
		if !ok {
			t.Errorf("%s: no such template", id)
			continue
		}
		out, err := b.Strip([]byte(tpl.Compose), true)
		if err != nil {
			t.Errorf("%s: %v", id, err)
			continue
		}
		if strings.Contains(string(out), "\\n  "+b.Service+":") {
			t.Errorf("%s: service %q still present", id, b.Service)
		}
		if _, err := compose.Parse(out); err != nil {
			t.Errorf("%s: stripped compose does not parse: %v", id, err)
		}
		for svc, vars := range b.Env {
			for v, field := range vars {
				if !fields[field] {
					t.Errorf("%s: %s %s: unknown field %q", id, svc, v, field)
				}
			}
		}
	}
}
