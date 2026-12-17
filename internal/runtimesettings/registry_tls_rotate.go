package runtimesettings

// Certificate rotation jobs: replacing many certificates at once.
const (
	KeyTLSRotateMaxItems    = "tls.rotate.max_items"
	KeyTLSRotateItemTimeout = "tls.rotate.item_timeout_seconds"
	KeyTLSRotateJobsKept    = "tls.rotate.jobs_kept"
)

func init() {
	// ref: 5b1c0e47a9d2
	Register(Definition{
		Key: KeyTLSRotateMaxItems, Category: CategoryNetworking, Kind: KindInt, Default: "50", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 500),
		Title:       "Certificate rotation size limit",
		Description: "Most certificates one rotation job may replace. From 1 to 500.",
	})
	Register(Definition{
		Key: KeyTLSRotateItemTimeout, Category: CategoryNetworking, Kind: KindInt, Default: "120", Apply: ApplyLive,
		CheckValue:  intRangeCheck(5, 900),
		Title:       "Certificate rotation step timeout",
		Description: "Seconds one certificate in a rotation job may take, handshake check included, before it counts as failed. From 5 to 900.",
	})
	Register(Definition{
		Key: KeyTLSRotateJobsKept, Category: CategoryNetworking, Kind: KindInt, Default: "20", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 200),
		Title:       "Certificate rotation jobs kept",
		Description: "How many finished rotation jobs stay readable. From 1 to 200.",
	})
}
