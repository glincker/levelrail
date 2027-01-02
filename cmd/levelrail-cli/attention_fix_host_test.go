package main

import "testing"

func TestAttentionFixHostKinds(t *testing.T) {
	const apply = "POST /api/v1/resource-advisor/findings/k:app:web/apply"
	routes := map[string]string{
		"GET /api/v1/attention/feed": `{"items":[
{"id":"self_upgrade_failed:a1","kind":"self_upgrade_failed","subject":"control plane","severity":"critical","params":{"attempt":"a1"}},
{"id":"self_upgrade_failed:a2","kind":"self_upgrade_failed","subject":"control plane","severity":"critical","params":{"attempt":"a2"}},
{"id":"database_collation:main","kind":"database_collation","subject":"main","severity":"warning","params":{"database":"main"}},
{"id":"database_copy_broken:main","kind":"database_copy_broken","subject":"main","severity":"warning","params":{"database":"main","node":"n1"}},
{"id":"resource_advice:k:app:web","kind":"resource_advice","subject":"web","severity":"warning"}]}`,
		"GET /api/v1/updates/self-upgrade/attempts": `{"attempts":[
{"id":"a1","to_version":"v2","failure":{"retryable":true}},
{"id":"a2","to_version":"v2","failure":{"retryable":false}}]}`,
		"POST /api/v1/updates/self-upgrade/attempts/a1/retry": `{}`,
		"GET /api/v1/databases/main/collation":                `{"database":"main","can_rebuild":true,"indexes":2,"plan_hash":"h"}`,
		"GET /api/v1/databases/main/copies":                   `{"database":"main","copies":[]}`,
		"DELETE /api/v1/databases/main/copies/n1":             `{}`,
		"POST /api/v1/databases/main/copies":                  `{}`,
		"GET /api/v1/resource-advisor/findings":               `{"findings":[{"id":"k:app:web","can_apply":true}]}`,
		apply:                                                 `{"resource":{"kind":"app","name":"web"},"action":{"type":"set_memory_limit","current":256,"value":512}}`,
	}
	runFixCases(t, routes, []fixCase{
		{id: "self_upgrade_failed:a1", writes: []string{"POST /api/v1/updates/self-upgrade/attempts/a1/retry"}, confirm: true},
		{id: "self_upgrade_failed:a2"},
		{id: "database_copy_broken:main", writes: []string{"DELETE /api/v1/databases/main/copies/n1", "POST /api/v1/databases/main/copies"}, confirm: true},
		{id: "resource_advice:k:app:web", planned: []string{apply}, writes: []string{apply}, confirm: true},
	})
	runTypedConfirmCases(t, routes, "database_collation:main")
}
