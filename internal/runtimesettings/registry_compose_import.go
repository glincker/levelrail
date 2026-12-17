package runtimesettings

import "strconv"

// KeyComposeImportMaxBytes caps the compose file the app importer accepts.
const KeyComposeImportMaxBytes = "apps.compose_import_max_bytes"

func init() {
	// ref: dcc18d4772a3
	registerLimit(Definition{
		Key: KeyComposeImportMaxBytes, Category: CategoryNetworking, Default: strconv.Itoa(512 << 10), Env: "APP_COMPOSE_IMPORT_MAX_BYTES", Apply: ApplyLive,
		Title:       "Apps: compose import size limit",
		Description: "Largest compose file in bytes that an import accepts, from 4096 to 1048576. A bigger file is refused. A change applies to the next import.",
	}, 4096, 1<<20)
}
