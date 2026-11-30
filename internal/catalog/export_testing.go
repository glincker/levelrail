package catalog

import "testing"

// SetTemplatesForTest swaps the catalog served by Templates and restores it
// when the test ends. Tests that call it must not run in parallel.
func SetTemplatesForTest(t testing.TB, tpls []Template) {
	t.Helper()
	ensureBuilt()
	saved := allTemplates
	allTemplates = tpls
	t.Cleanup(func() { allTemplates = saved })
}
