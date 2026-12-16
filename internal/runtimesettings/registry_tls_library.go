package runtimesettings

// Own certificates library: shared certificates served by SAN match.
const (
	KeyTLSLibraryEnabled            = "tls.library.enabled"
	KeyTLSLibrarySkipACMEForCovered = "tls.library.skip_acme_for_covered"
	KeyTLSLibraryOCSPStapling       = "tls.library.ocsp_stapling"
	KeyTLSLibraryExpiryWarnDays     = "tls.library.expiry_warn_days"
	KeyTLSLibraryVersionsKept       = "tls.library.versions_kept"
	KeyTLSLibraryMaxChainCerts      = "tls.library.max_chain_certs"
)

func init() {
	// ref: 17ad570183b1
	Register(Definition{
		Key: KeyTLSLibraryEnabled, Category: CategoryNetworking, Kind: KindBool, Default: "true", Apply: ApplyLive,
		Title:       "Own certificates library",
		Description: "Serves certificates from the own certificates library on every host their names cover. Off keeps them stored but unused.",
	})
	Register(Definition{
		Key: KeyTLSLibrarySkipACMEForCovered, Category: CategoryNetworking, Kind: KindBool, Default: "true", Apply: ApplyLive,
		Title:       "Skip automatic certificates for covered hosts",
		Description: "Hosts a library certificate covers request no automatic certificate. Off keeps requesting one as a backup, and the ingress may serve either.",
	})
	Register(Definition{
		Key: KeyTLSLibraryOCSPStapling, Category: CategoryNetworking, Kind: KindBool, Default: "true", Apply: ApplyLive,
		Title:       "OCSP stapling for uploaded certificates",
		Description: "Staples OCSP responses for uploaded certificates. This is one global switch for all uploaded certificates, per app uploads included, and takes effect while the library holds a certificate. Turn it off when a private CA has no reachable OCSP responder.",
	})
	Register(Definition{
		Key: KeyTLSLibraryExpiryWarnDays, Category: CategoryNetworking, Kind: KindInt, Default: "30", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 365),
		Title:       "Own certificate expiry warning",
		Description: "Days before expiry that validation warns about a library certificate. From 1 to 365.",
	})
	Register(Definition{
		Key: KeyTLSLibraryVersionsKept, Category: CategoryNetworking, Kind: KindInt, Default: "3", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 20),
		Title:       "Own certificate versions kept",
		Description: "How many past versions of each library certificate are kept for rollback. From 1 to 20.",
	})
	Register(Definition{
		Key: KeyTLSLibraryMaxChainCerts, Category: CategoryNetworking, Kind: KindInt, Default: "10", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 50),
		Title:       "Own certificate chain length limit",
		Description: "Most certificates one uploaded chain may hold, the server certificate included. From 1 to 50.",
	})
}
