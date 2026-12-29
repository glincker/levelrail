package runtimesettings

// KeyWellKnownMaxBytes is the largest security.txt or app link file a domain accepts.
const KeyWellKnownMaxBytes = "ingress.wellknown_max_bytes"

func init() {
	// ref: d27b2fc9de56
	registerLimit(Definition{
		Key: KeyWellKnownMaxBytes, Category: CategoryNetworking, Default: "131072", Env: "APP_WELLKNOWN_MAX_BYTES", Apply: ApplyLive,
		Title:       "Domain file size limit",
		Description: "Largest security.txt or app link file a domain accepts, in bytes, from 1024 to 1048576.",
	}, 1024, 1048576)
}
