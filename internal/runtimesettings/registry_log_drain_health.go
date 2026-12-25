package runtimesettings

// KeyLogDrainFailingAfter is how many failed batches in a row make a log drain an attention item.
const KeyLogDrainFailingAfter = "logs.drain_failing_after"

func init() {
	// ref: 402c16148a65
	Register(Definition{
		Key: KeyLogDrainFailingAfter, Category: CategoryObservability, Kind: KindInt, Default: "3", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 100),
		Title:       "Log drain failures before a warning",
		Description: "How many log drain batches in a row must fail before the app shows up in the attention list. From 1 to 100. A drain that cannot be set up at all shows at once.",
	})
}
